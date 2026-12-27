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

package deploy

import (
	"context"
	"fmt"
	"lvx-deploy/internal/deploy/deployment"
	"time"

	"lvx-deploy/internal/planner"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

// forEachPlanAssetDelete runs body for plan assets marked ActionDelete.
// When onlyIDs is non-nil, only matching IDs are processed (image early-delete path).
func forEachPlanAssetDelete[T any](
	items []T,
	onlyIDs map[string]struct{},
	id func(T) string,
	onDeploy func(T) common.Action,
	body func(T) error,
) error {
	for _, item := range items {
		if onDeploy(item) != common.ActionDelete {
			continue
		}
		if onlyIDs != nil {
			if _, ok := onlyIDs[id(item)]; !ok {
				continue
			}
		}
		if err := body(item); err != nil {
			return err
		}
	}
	return nil
}

func removePlanAssetsByID[T any](items []T, deleted map[string]struct{}, id func(T) string) []T {
	if len(deleted) == 0 {
		return items
	}
	remaining := make([]T, 0, len(items))
	for _, item := range items {
		if _, removed := deleted[id(item)]; !removed {
			remaining = append(remaining, item)
		}
	}
	return remaining
}

// deleteModels removes S3 artifacts for all plan models planned for deletion.
// It runs last in the deploy sequence - after all infrastructure has been torn
// down - because models are pure S3 assets with no infrastructure dependents.
func (o *Orchestrator) deleteModels(ctx context.Context) error {
	provider := o.Providers[common.ProviderAWS]
	bucket := ""
	if o.StateProject.Provider.AWS != nil {
		bucket = o.StateProject.Provider.AWS.Storage.BucketName
	}

	err := forEachPlanAssetDelete(o.Project.Assets.Models, nil,
		func(m plan.Model) string { return m.ID },
		func(m plan.Model) common.Action { return m.OnDeploy },
		func(model plan.Model) error {
			capability, capErr := requireCapability[ModelDeleteProvider](provider, "model deletion")
			if capErr != nil {
				return capErr
			}
			stateModel := findStateModel(o.StateProject.Models, model.ID)
			if stateModel == nil {
				stateModel = &state.Model{Component: state.ComponentIDName(model.ID, model.Name)}
			}

			o.renderer.OnModelDeleteStart(model.Name, model.ID)
			o.markModelJournalRunning(*stateModel, state.OperationDelete, types.StepAWSModelDeleteStart)
			if err := o.persistStateOnFailure(); err != nil {
				return fmt.Errorf("failed to persist model %s delete start: %w", model.Name, err)
			}

			if err := capability.DeleteModel(ctx, *stateModel, bucket, func(event deployment.StepEvent) error {
				o.renderer.OnModelStepEvent(event)
				if err := o.updateModelJournalFromStepEvent(model.ID, state.OperationDelete, event); err != nil {
					return err
				}
				return o.persistStateOnFailure()
			}); err != nil {
				o.markModelDeleteFailed(model.ID, err)
				if persistErr := o.persistStateOnFailure(); persistErr != nil {
					return fmt.Errorf("failed to delete model %s: %w (also failed to persist state: %v)", model.Name, err, persistErr)
				}
				return fmt.Errorf("failed to delete model %s: %w", model.Name, err)
			}

			o.updateModelStateAfterDeleteSuccess(model.ID)
			o.purgeModelStagingQueueTask(model.ID)
			o.updatePlanAfterModelDeleteSuccess(map[string]struct{}{model.ID: {}})
			if err := o.saveProjects(); err != nil {
				return fmt.Errorf("failed to persist model %s deletion: %w", model.Name, err)
			}
			o.renderer.OnModelDeleteSuccess(model.Name, model.ID)
			return nil
		})
	if err != nil {
		return err
	}
	return nil
}

func findStateModel(models []state.Model, modelID string) *state.Model {
	for i := range models {
		if models[i].ID == modelID {
			return &models[i]
		}
	}
	return nil
}

func (o *Orchestrator) markModelJournalRunning(model state.Model, operation state.Operation, stepKey string) {
	now := time.Now().UTC().Format(time.RFC3339)
	var existing *state.AWSDeployJournal
	for i := range o.StateProject.Models {
		if o.StateProject.Models[i].ID != model.ID {
			continue
		}
		o.StateProject.Models[i].Status = state.ModelStatusDeleting
		if o.StateProject.Models[i].AWS == nil {
			o.StateProject.Models[i].AWS = &state.ModelAWS{}
		}
		if o.StateProject.Models[i].AWS.DeployJournal != nil {
			existing = o.StateProject.Models[i].AWS.DeployJournal
		}
		o.StateProject.Models[i].AWS.DeployJournal = beginAssetDeleteJournal(existing, operation, stepKey, now)
		return
	}
	model.Status = state.ModelStatusDeleting
	if model.AWS == nil {
		model.AWS = &state.ModelAWS{}
	}
	if model.AWS.DeployJournal != nil {
		existing = model.AWS.DeployJournal
	}
	model.AWS.DeployJournal = beginAssetDeleteJournal(existing, operation, stepKey, now)
	o.StateProject.Models = append(o.StateProject.Models, model)
}

func (o *Orchestrator) updateModelJournalFromStepEvent(modelID string, operation state.Operation, event deployment.StepEvent) error {
	for i := range o.StateProject.Models {
		if o.StateProject.Models[i].ID != modelID {
			continue
		}
		if o.StateProject.Models[i].AWS == nil {
			o.StateProject.Models[i].AWS = &state.ModelAWS{}
		}
		o.StateProject.Models[i].AWS.DeployJournal = recordAssetDeleteStep(
			o.StateProject.Models[i].AWS.DeployJournal,
			operation,
			event.StepKey,
			event.Status,
			event.Error,
			event.Timestamp,
			types.StepAWSModelDeleteComplete,
		)
		return nil
	}
	return fmt.Errorf("model %s not found in state while processing delete step event", modelID)
}

func (o *Orchestrator) markModelDeleteFailed(modelID string, cause error) {
	for i := range o.StateProject.Models {
		if o.StateProject.Models[i].ID != modelID {
			continue
		}
		if o.StateProject.Models[i].AWS == nil {
			o.StateProject.Models[i].AWS = &state.ModelAWS{}
		}
		o.StateProject.Models[i].Status = state.ModelStatusError
		o.StateProject.Models[i].AWS.DeployJournal = failAssetDeleteJournal(
			o.StateProject.Models[i].AWS.DeployJournal,
			state.OperationDelete,
			types.StepAWSModelDeleteStart,
			types.StepAWSModelDeleteComplete,
			cause,
		)
		return
	}
}

func (o *Orchestrator) updateModelStateAfterDeleteSuccess(modelID string) {
	for i := range o.StateProject.Models {
		if o.StateProject.Models[i].ID == modelID {
			o.StateProject.Models = append(o.StateProject.Models[:i], o.StateProject.Models[i+1:]...)
			return
		}
	}
}

func (o *Orchestrator) purgeModelStagingQueueTask(modelID string) {
	if o.StateProject.Provider.AWS == nil {
		return
	}
	o.updateObservedAWS(func(aws *state.ProviderAWS) { aws.TempEC2Workers.PurgeModelStagingTask(modelID) })
}

func (o *Orchestrator) updatePlanAfterModelDeleteSuccess(deletedModelIDs map[string]struct{}) {
	o.Project.Assets.Models = removePlanAssetsByID(o.Project.Assets.Models, deletedModelIDs, func(m plan.Model) string { return m.ID })
	if o.workspace != nil {
		o.workspace.desired.Models = removePlanAssetsByID(o.workspace.desired.Models, deletedModelIDs, func(m plan.Model) string { return m.ID })
	}
}

// deleteImagesBeforeBuild removes unreferenced images planned for deletion before
// unrelated image builds in the same deploy.
func (o *Orchestrator) deleteImagesBeforeBuild(ctx context.Context) error {
	ids := o.imageDeleteIDsBeforeBuild()
	if len(ids) == 0 {
		return nil
	}
	if err := o.deleteImages(ctx, ids); err != nil {
		return err
	}
	if err := o.saveProjects(); err != nil {
		return fmt.Errorf("failed to persist early image delete progress: %w", err)
	}
	return nil
}

func (o *Orchestrator) imageDeleteIDsBeforeBuild() map[string]struct{} {
	if o.ExecutionPlan == nil {
		return nil
	}
	before, _ := planner.PartitionImageDeletes(o.Project.Services, o.ExecutionPlan.Diff.Images.ToDestroy)
	if len(before) == 0 {
		return nil
	}
	ids := make(map[string]struct{}, len(before))
	for _, img := range before {
		ids[img.ID] = struct{}{}
	}
	return ids
}

// deleteImages deregisters built AMIs for plan images planned for deletion.
// When onlyIDs is non-nil, only those image IDs are processed. Runs after services
// are torn down when AMIs may still be referenced by launch templates until service
// delete completes; unreferenced deletes may run earlier via deleteImagesBeforeBuild.
func (o *Orchestrator) deleteImages(ctx context.Context, onlyIDs map[string]struct{}) error {
	provider := o.Providers[common.ProviderAWS]

	region := ""
	if o.Project.Provider.AWS != nil {
		region = o.Project.Provider.AWS.Region
	}
	if region == "" && o.StateProject.Provider.AWS != nil {
		region = o.StateProject.Provider.AWS.Region
	}

	bucket := ""
	if o.StateProject.Provider.AWS != nil {
		bucket = o.StateProject.Provider.AWS.Storage.BucketName
	}

	err := forEachPlanAssetDelete(o.Project.Assets.Images, onlyIDs,
		func(img plan.Image) string { return img.ID },
		func(img plan.Image) common.Action { return img.OnDeploy },
		func(img plan.Image) error {
			capability, capErr := requireCapability[ImageDeleteProvider](provider, "image deletion")
			if capErr != nil {
				return capErr
			}
			stateImg := findStateImage(o.StateProject.Images, img.ID)
			if stateImg == nil {
				stateImg = &state.Image{Component: state.ComponentIDName(img.ID, img.Name)}
			}

			o.renderer.OnImageDeleteStart(img.Name, img.ID)
			o.markImageJournalRunning(*stateImg, state.OperationDelete, types.StepAWSImageDeleteStart)
			if err := o.persistStateOnFailure(); err != nil {
				return fmt.Errorf("failed to persist image %s delete start: %w", img.Name, err)
			}

			if err := capability.DeleteImage(ctx, *stateImg, region, bucket, func(event deployment.StepEvent) error {
				o.renderer.OnImageStepEvent(event)
				if err := o.updateImageJournalFromStepEvent(img.ID, state.OperationDelete, event); err != nil {
					return err
				}
				return o.persistStateOnFailure()
			}); err != nil {
				o.markImageDeleteFailed(img.ID, err)
				if persistErr := o.persistStateOnFailure(); persistErr != nil {
					return fmt.Errorf("failed to delete image %s: %w (also failed to persist state: %v)", img.Name, err, persistErr)
				}
				return fmt.Errorf("failed to delete image %s: %w", img.Name, err)
			}

			o.updateImageStateAfterDeleteSuccess(img.ID)
			o.updatePlanAfterImageDeleteSuccess(map[string]struct{}{img.ID: {}})
			if err := o.saveProjects(); err != nil {
				return fmt.Errorf("failed to persist image %s deletion: %w", img.Name, err)
			}
			o.renderer.OnImageDeleteSuccess(img.Name)
			return nil
		})
	if err != nil {
		return err
	}
	return nil
}

func findStateImage(images []state.Image, imageID string) *state.Image {
	for i := range images {
		if images[i].ID == imageID {
			return &images[i]
		}
	}
	return nil
}

func (o *Orchestrator) markImageJournalRunning(image state.Image, operation state.Operation, stepKey string) {
	now := time.Now().UTC().Format(time.RFC3339)
	var existing *state.AWSDeployJournal
	for i := range o.StateProject.Images {
		if o.StateProject.Images[i].ID != image.ID {
			continue
		}
		o.StateProject.Images[i].Status = state.ImageStatusDeleting
		if o.StateProject.Images[i].AWS == nil {
			o.StateProject.Images[i].AWS = &state.ImageAWS{}
		}
		if o.StateProject.Images[i].AWS.DeployJournal != nil {
			existing = o.StateProject.Images[i].AWS.DeployJournal
		}
		o.StateProject.Images[i].AWS.DeployJournal = beginAssetDeleteJournal(existing, operation, stepKey, now)
		return
	}
	image.Status = state.ImageStatusDeleting
	if image.AWS == nil {
		image.AWS = &state.ImageAWS{}
	}
	if image.AWS.DeployJournal != nil {
		existing = image.AWS.DeployJournal
	}
	image.AWS.DeployJournal = beginAssetDeleteJournal(existing, operation, stepKey, now)
	o.StateProject.Images = append(o.StateProject.Images, image)
}

func (o *Orchestrator) updateImageJournalFromStepEvent(imageID string, operation state.Operation, event deployment.StepEvent) error {
	for i := range o.StateProject.Images {
		if o.StateProject.Images[i].ID != imageID {
			continue
		}
		if o.StateProject.Images[i].AWS == nil {
			o.StateProject.Images[i].AWS = &state.ImageAWS{}
		}
		o.StateProject.Images[i].AWS.DeployJournal = recordAssetDeleteStep(
			o.StateProject.Images[i].AWS.DeployJournal,
			operation,
			event.StepKey,
			event.Status,
			event.Error,
			event.Timestamp,
			types.StepAWSImageDeleteComplete,
		)
		return nil
	}
	return fmt.Errorf("image %s not found in state while processing delete step event", imageID)
}

func (o *Orchestrator) markImageDeleteFailed(imageID string, cause error) {
	for i := range o.StateProject.Images {
		if o.StateProject.Images[i].ID != imageID {
			continue
		}
		if o.StateProject.Images[i].AWS == nil {
			o.StateProject.Images[i].AWS = &state.ImageAWS{}
		}
		o.StateProject.Images[i].Status = state.ImageStatusError
		o.StateProject.Images[i].AWS.DeployJournal = failAssetDeleteJournal(
			o.StateProject.Images[i].AWS.DeployJournal,
			state.OperationDelete,
			types.StepAWSImageDeleteStart,
			types.StepAWSImageDeleteComplete,
			cause,
		)
		return
	}
}

func (o *Orchestrator) updateImageStateAfterDeleteSuccess(imageID string) {
	for i := range o.StateProject.Images {
		if o.StateProject.Images[i].ID == imageID {
			o.StateProject.Images = append(o.StateProject.Images[:i], o.StateProject.Images[i+1:]...)
			return
		}
	}
}

func (o *Orchestrator) updatePlanAfterImageDeleteSuccess(deletedImageIDs map[string]struct{}) {
	o.Project.Assets.Images = removePlanAssetsByID(o.Project.Assets.Images, deletedImageIDs, func(img plan.Image) string { return img.ID })
	if o.workspace != nil {
		o.workspace.desired.Images = removePlanAssetsByID(o.workspace.desired.Images, deletedImageIDs, func(img plan.Image) string { return img.ID })
	}
}
