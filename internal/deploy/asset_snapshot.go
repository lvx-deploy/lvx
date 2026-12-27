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
	"maps"
	"slices"

	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/state"
)

// copyValue isolates a pointer whose value contains no mutable references.
func copyValue[T any](value *T) *T {
	if value == nil {
		return nil
	}
	copy := *value
	return &copy
}

func cloneDeployJournal(journal *state.AWSDeployJournal) *state.AWSDeployJournal {
	if journal == nil {
		return nil
	}
	result := *journal
	result.StepOrder = slices.Clone(journal.StepOrder)
	result.Resources = maps.Clone(journal.Resources)
	result.Steps = maps.Clone(journal.Steps)
	for key, step := range result.Steps {
		step.Ops = slices.Clone(step.Ops)
		result.Steps[key] = step
	}
	return &result
}

func cloneStagingError(source *common.StagingError) *common.StagingError {
	if source == nil {
		return nil
	}
	result := *source
	result.Diagnostics = slices.Clone(source.Diagnostics)
	if source.Container != nil {
		container := *source.Container
		container.ExitCode = copyValue(container.ExitCode)
		container.OOMKilled = copyValue(container.OOMKilled)
		result.Container = &container
	}
	return &result
}

func cloneStagingProgress(progress common.StagingProgress) common.StagingProgress {
	progress.Checklist = slices.Clone(progress.Checklist)
	progress.UpdatedAt = copyValue(progress.UpdatedAt)
	progress.Total.StartedAt = copyValue(progress.Total.StartedAt)
	progress.Total.CompletedAt = copyValue(progress.Total.CompletedAt)
	progress.Downloaded.StartedAt = copyValue(progress.Downloaded.StartedAt)
	progress.Downloaded.CompletedAt = copyValue(progress.Downloaded.CompletedAt)
	progress.Uploaded.StartedAt = copyValue(progress.Uploaded.StartedAt)
	progress.Uploaded.CompletedAt = copyValue(progress.Uploaded.CompletedAt)
	return progress
}

func cloneStagingWorker(source *common.StagingWorkerSnapshot) *common.StagingWorkerSnapshot {
	if source == nil {
		return nil
	}
	worker := *source
	worker.LaunchedAt = copyValue(worker.LaunchedAt)
	worker.LastHeartbeatAt = copyValue(worker.LastHeartbeatAt)
	worker.StoppedAt = copyValue(worker.StoppedAt)
	worker.UpdatedAt = copyValue(worker.UpdatedAt)
	worker.Error = cloneStagingError(worker.Error)
	return &worker
}

func cloneModelSource(source common.ModelSource) common.ModelSource {
	if source.HuggingFace != nil {
		hf := *source.HuggingFace
		hf.SafetensorsParametersByDtype = maps.Clone(hf.SafetensorsParametersByDtype)
		source.HuggingFace = &hf
	}
	return source
}

func cloneObservedModels(models []state.Model) []state.Model {
	result := slices.Clone(models)
	for i := range result {
		model := &result[i]
		model.Meta.UpdatedAt = copyValue(model.Meta.UpdatedAt)
		model.Source = cloneModelSource(model.Source)
		model.Staging.Progress = cloneStagingProgress(model.Staging.Progress)
		model.Staging.Error = cloneStagingError(model.Staging.Error)
		model.Staging.StartedAt = copyValue(model.Staging.StartedAt)
		model.Staging.CompletedAt = copyValue(model.Staging.CompletedAt)
		model.Staging.UpdatedAt = copyValue(model.Staging.UpdatedAt)
		if model.AWS != nil {
			aws := *model.AWS
			aws.DeployJournal = cloneDeployJournal(aws.DeployJournal)
			model.AWS = &aws
		}
	}
	return result
}

func cloneObservedImages(images []state.Image) []state.Image {
	result := slices.Clone(images)
	for i := range result {
		image := &result[i]
		image.Meta.UpdatedAt = copyValue(image.Meta.UpdatedAt)
		image.Build.Destination.RootSnapshotIDs = slices.Clone(image.Build.Destination.RootSnapshotIDs)
		image.Build.Progress = cloneStagingProgress(image.Build.Progress)
		image.Build.Error = cloneStagingError(image.Build.Error)
		image.Build.StartedAt = copyValue(image.Build.StartedAt)
		image.Build.CompletedAt = copyValue(image.Build.CompletedAt)
		image.Build.UpdatedAt = copyValue(image.Build.UpdatedAt)
		image.Build.Worker = cloneStagingWorker(image.Build.Worker)
		if image.AWS != nil {
			aws := *image.AWS
			aws.DeployJournal = cloneDeployJournal(aws.DeployJournal)
			image.AWS = &aws
		}
	}
	return result
}
