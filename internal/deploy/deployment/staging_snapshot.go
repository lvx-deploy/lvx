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

package deployment

import (
	"lvx-deploy/internal/types/common"
	"maps"
	"slices"
)

func CloneStagingQueue(queue common.StagingQueue) common.StagingQueue {
	queue.Worker = cloneStagingWorker(queue.Worker)
	queue.CreatedAt = copyValue(queue.CreatedAt)
	queue.UpdatedAt = copyValue(queue.UpdatedAt)
	queue.Tasks = slices.Clone(queue.Tasks)
	for i := range queue.Tasks {
		task := &queue.Tasks[i]
		if task.Source.HuggingFace != nil {
			hf := *task.Source.HuggingFace
			hf.SafetensorsParametersByDtype = maps.Clone(hf.SafetensorsParametersByDtype)
			task.Source.HuggingFace = &hf
		}
		task.Source.DockerHub = copyValue(task.Source.DockerHub)
		task.Destination.S3 = copyValue(task.Destination.S3)
		task.Destination.ECR = copyValue(task.Destination.ECR)
		if task.Destination.AMI != nil {
			ami := *task.Destination.AMI
			ami.RootSnapshotIDs = slices.Clone(ami.RootSnapshotIDs)
			ami.ContainerStartCommand = slices.Clone(ami.ContainerStartCommand)
			if ami.ModelSource != nil {
				source := cloneModelSource(*ami.ModelSource)
				ami.ModelSource = &source
			}
			task.Destination.AMI = &ami
		}
		task.Progress = cloneStagingProgress(task.Progress)
		task.Error = cloneStagingError(task.Error)
		task.CreatedAt = copyValue(task.CreatedAt)
		task.StartedAt = copyValue(task.StartedAt)
		task.CompletedAt = copyValue(task.CompletedAt)
		task.UpdatedAt = copyValue(task.UpdatedAt)
	}
	return queue
}

func copyValue[T any](value *T) *T {
	if value == nil {
		return nil
	}
	copy := *value
	return &copy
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
