// Copyright 2026 Lucas Verdante
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package image

import (
	"context"
	"fmt"
	"time"

	"lvx-deploy/internal/inferencepolicy"
	"lvx-deploy/internal/instance"
	"lvx-deploy/internal/repository"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/plan"
)

type updater struct{}

func (u *updater) UpdateComponent(ctx context.Context, component *plan.Image, editOpts *ImageEditOptions) (*plan.Image, error) {
	img := *component

	if editOpts.Name != nil {
		img.Name = *editOpts.Name
	}
	if editOpts.Desc != nil {
		img.Desc = *editOpts.Desc
	}

	changeInputs := editOpts.ModelSet || editOpts.RuntimeSet || editOpts.InstanceTypeSet
	if !changeInputs && !editOpts.tuningChanged() {
		now := time.Now().UTC()
		img.Meta.UpdatedAt = &now
		return &img, nil
	}

	project, err := loadMergedProject(ctx)
	if err != nil {
		return nil, err
	}
	if img.OnDeploy == common.ActionDelete {
		return nil, fmt.Errorf("restore the image before changing build settings")
	}
	retry := false
	for _, si := range project.Assets.StateImages {
		if si.ID != img.ID {
			continue
		}
		if si.CanRetune() && !editOpts.ModelSet && !editOpts.RuntimeSet && img.Resolved != nil {
			retry = true
			break
		}
		return nil, fmt.Errorf(
			"image model, runtime, instance type, and serving settings cannot be changed after build; only a stopped failed build without an AMI or snapshots can be retuned in place",
		)
	}

	var modelEntry *plan.Model
	if editOpts.ModelSet {
		modelEntry, _, err = ensureModel(ctx, project, editOpts.Model)
		if err != nil {
			return nil, err
		}
		img.ModelID = modelEntry.ID
	} else if !retry && (changeInputs || img.Resolved == nil) {
		modelEntry = findModelByID(project, img.ModelID)
	}
	if modelEntry == nil && !editOpts.ModelSet && img.Resolved != nil {
		// Keep the pinned model for tuning and retries. Direct image builds
		// may also have no standalone model in the plan.
		modelEntry = &plan.Model{
			Component: plan.Component{ID: img.ModelID},
			Ref:       img.Resolved.Model.Ref,
			Resolved:  &plan.ModelResolution{Source: img.Resolved.Model.Source},
		}
	}
	if modelEntry == nil {
		return nil, fmt.Errorf("linked model %q not found in project", img.ModelID)
	}
	settings, err := editOpts.settings(img.Inference)
	if err != nil {
		return nil, err
	}
	if changeInputs {
		modelEntry = hydrateModelConfig(ctx, modelEntry, len(editOpts.RuntimeArgs) > 0)
	}
	if snapshot, ok := imageModelSnapshot(modelEntry); ok && !inferencepolicy.KnownMultimodal(snapshot.Source) {
		if err := validateModelPipelinePolicy(ctx, snapshot, editOpts.RuntimeSet || !editOpts.ModelSet, plan.RuntimeResolution{}, inferencepolicy.ActionUpdate, editPipelineCorrection(img.ID, editOpts)); err != nil {
			return nil, err
		}
	}
	runtimeRes, err := imageRuntimeResolution(ctx, project, &img, editOpts)
	if err != nil {
		return nil, err
	}
	if modelSnapshot, ok := imageModelSnapshot(modelEntry); ok {
		runtimeExplicit := editOpts.RuntimeSet || !editOpts.ModelSet
		if err := validateModelPipelinePolicy(ctx, modelSnapshot, runtimeExplicit, runtimeRes, inferencepolicy.ActionUpdate, editPipelineCorrection(img.ID, editOpts)); err != nil {
			return nil, err
		}
	}

	choice, saved := savedImageInstance(img)
	if changeInputs || !saved {
		instanceType := img.InstanceType
		if editOpts.InstanceTypeSet {
			instanceType = editOpts.InstanceType
		}
		choice, err = instance.ResolveImage(ctx, project, instanceType)
		if err != nil {
			return nil, err
		}
	}
	editOpts.instanceOfferings = choice.Offerings
	if err := validateImageInstancePolicy(
		ctx,
		choice,
		inferencepolicy.ActionUpdate,
		imageInstancePolicyComponent(img.Name, img.ID, ""),
		imageEditInstanceCorrection(img.ID),
	); err != nil {
		return nil, err
	}

	resolved, err := resolveImage(*modelEntry, runtimeRes, choice.Type, choice.Architecture, choice.Accelerator)
	if err != nil {
		return nil, err
	}
	resolved.GPU = choice.GPU
	if err := applyInference(resolved, settings); err != nil {
		return nil, err
	}
	img.Inference = settings
	img.InstanceType = choice.Type
	img.Resolved = resolved

	now := time.Now().UTC()
	img.Meta.UpdatedAt = &now
	return &img, nil
}

func savedImageInstance(img plan.Image) (instance.Choice, bool) {
	r := img.Resolved
	if r == nil || img.InstanceType == "" || r.Architecture == "" || r.Accelerator == "" {
		return instance.Choice{}, false
	}
	gpu := r.GPU
	if gpu == nil || gpu.InstanceType != img.InstanceType || gpu.Count <= 0 || gpu.MemoryMiB <= 0 {
		return instance.Choice{}, false
	}
	return instance.Choice{Type: img.InstanceType, Architecture: r.Architecture, Accelerator: r.Accelerator, GPU: gpu}, true
}

func imageRuntimeResolution(ctx context.Context, _ *types.Project, img *plan.Image, editOpts *ImageEditOptions) (plan.RuntimeResolution, error) {
	if editOpts.RuntimeSet {
		runtimeRes, _, err := ensureRuntime(ctx, nil, editOpts.Runtime)
		if err != nil {
			return plan.RuntimeResolution{}, err
		}
		return runtimeRes, nil
	}

	if img.Resolved != nil && img.Resolved.Runtime.Digest != "" {
		return runtimeResolutionFromSnapshot(img.Resolved.Runtime), nil
	}

	return plan.RuntimeResolution{}, fmt.Errorf("image has no resolved runtime metadata")
}

func (u *updater) ValidateCanUpdate(project types.Project, img *plan.Image, excludeID string) error {
	if img.Name == "" {
		return nil
	}
	for _, existing := range project.Assets.Images {
		if existing.Name == img.Name && existing.ID != excludeID {
			return fmt.Errorf("a image named %q already exists", img.Name)
		}
	}
	return nil
}

func loadMergedProject(ctx context.Context) (*types.Project, error) {
	repo := repository.FromContext(ctx)
	statePrj, planPrj, err := repo.ReadBothProjects()
	if err != nil {
		return nil, err
	}
	project, err := repository.MergeProjects(planPrj, statePrj)
	if err != nil {
		return nil, err
	}
	return &project, nil
}
