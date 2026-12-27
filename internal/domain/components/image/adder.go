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
	"strings"
	"time"

	"lvx-deploy/internal/catalog"
	"lvx-deploy/internal/id"
	"lvx-deploy/internal/inferencepolicy"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/plan"
)

type adder struct{}

func (a *adder) AddNew(ctx context.Context, addOpts *ImageAddOptions, project *types.Project) (plan.Image, error) {

	modelEntry, _, err := ensureModel(ctx, project, addOpts.Model)
	if err != nil {
		return plan.Image{}, err
	}
	modelEntry = hydrateModelConfig(ctx, modelEntry, len(addOpts.RuntimeArgs) > 0)
	if snapshot, ok := imageModelSnapshot(modelEntry); ok && !inferencepolicy.KnownMultimodal(snapshot.Source) {
		if err := validateModelPipelinePolicy(ctx, snapshot, strings.TrimSpace(addOpts.Runtime) != "", plan.RuntimeResolution{}, inferencepolicy.ActionCreate, addPipelineCorrection(addOpts.Model)); err != nil {
			return plan.Image{}, err
		}
	}
	runtimeRes, runtimeResolved, choice, err := resolveRuntimeAndInstance(ctx, project, addOpts.Runtime, addOpts.InstanceType)
	if err != nil {
		return plan.Image{}, err
	}
	validatePipeline := func(entry *plan.Model) error {
		snapshot, ok := imageModelSnapshot(entry)
		if !ok {
			return nil
		}
		return validateModelPipelinePolicy(ctx, snapshot, strings.TrimSpace(addOpts.Runtime) != "", runtimeRes, inferencepolicy.ActionCreate, addPipelineCorrection(addOpts.Model))
	}
	if err := validatePipeline(modelEntry); err != nil {
		return plan.Image{}, err
	}
	addOpts.runtimeResolved = runtimeResolved
	addOpts.instanceJumpSection = choice.Jump
	addOpts.instanceJumpSkip = choice.JumpSkip
	addOpts.instanceOfferings = choice.Offerings
	instanceTypeVal := choice.Type
	if err := validateImageInstancePolicy(
		ctx,
		choice,
		inferencepolicy.ActionCreate,
		imageInstancePolicyComponent(addOpts.Name, "", addOpts.Model),
		imageAddInstanceCorrection(addOpts),
	); err != nil {
		return plan.Image{}, err
	}

	if modelEntry.Resolved == nil {
		return plan.Image{}, fmt.Errorf("missing resolved model metadata")
	}
	target := catalog.BuildTarget(modelEntry.Resolved.Source, runtimeSnapshotFromResolution(runtimeRes), instanceTypeVal)
	settings, err := addOpts.settingsForAdd(ctx, target)
	if err != nil {
		return plan.Image{}, err
	}
	resolved, err := resolveImage(*modelEntry, runtimeRes, instanceTypeVal, choice.Architecture, choice.Accelerator)
	if err != nil {
		return plan.Image{}, err
	}
	resolved.GPU = choice.GPU
	if err := applyInference(resolved, settings); err != nil {
		return plan.Image{}, err
	}

	return plan.Image{
		Component: plan.Component{
			Name: addOpts.Name,
			ID:   id.NewImageID(),
			Desc: addOpts.Desc,
			Meta: common.ComponentMeta{
				CreatedAt: time.Now().UTC(),
			},
		},
		ModelID:      modelEntry.ID,
		InstanceType: instanceTypeVal,
		Inference:    settings,
		Resolved:     resolved,
	}, nil
}

func (a *adder) ValidateCanAdd(project types.Project, img plan.Image) error {
	if img.Name == "" {
		return nil
	}
	for _, existing := range project.Assets.Images {
		if existing.Name == img.Name {
			return fmt.Errorf("a image named %q already exists", img.Name)
		}
	}
	return nil
}
