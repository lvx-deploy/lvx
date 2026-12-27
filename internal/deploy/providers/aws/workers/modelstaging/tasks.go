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

package modelstaging

import (
	"fmt"
	"time"

	"lvx-deploy/internal/defaults"
	"lvx-deploy/internal/deploy/providers/aws/workers/shared"
	"lvx-deploy/internal/id"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/plan"
)

// BuildModelS3Destination describes the model's staging objects in project storage.
func BuildModelS3Destination(bucket, modelID string) common.StagingDestinationS3 {
	prefix := defaults.ModelPrefix(modelID)
	return common.StagingDestinationS3{
		BucketName:  bucket,
		Prefix:      prefix,
		URI:         fmt.Sprintf("s3://%s/%s", bucket, prefix),
		ManifestKey: defaults.ModelManifestKey(modelID),
		ProgressKey: defaults.ModelStagingProgressKey(modelID),
	}
}

// EnsureModelTasks reconciles queued tasks with the requested models.
func EnsureModelTasks(queue *common.StagingQueue, models []plan.Model, bucket string, requeueFailed bool) {
	for _, model := range models {
		if model.OnDeploy == common.ActionDelete {
			continue
		}
		if model.Resolved == nil {
			continue
		}

		// Find an existing task for this model.
		found := false
		for i, task := range queue.Tasks {
			if task.ModelID != model.ID {
				continue
			}
			found = true
			if requeueFailed &&
				(task.Status == common.StagingTaskStatusFailed || task.Status == common.StagingTaskStatusCancelled) {
				shared.RequeueStagingTaskForRetry(&queue.Tasks[i])
			}
			break
		}

		if found {
			continue
		}

		// Create a new task.
		now := time.Now().UTC()
		dest := BuildModelS3Destination(bucket, model.ID)

		task := common.StagingTask{
			ID:      id.NewTaskID(),
			Type:    common.StagingTaskTypeModel,
			Status:  common.StagingTaskStatusQueued,
			ModelID: model.ID,
			Source:  BuildStagingTaskSource(model),
			Destination: common.StagingTaskDestination{
				Type: common.StagingDestinationTypeS3,
				S3:   &dest,
			},
			CreatedAt: &now,
			UpdatedAt: &now,
		}

		queue.Tasks = append(queue.Tasks, task)
	}
}

// BuildStagingTaskSource copies the resolved model source into a staging task.
func BuildStagingTaskSource(model plan.Model) common.StagingTaskSource {
	if model.Resolved == nil {
		return common.StagingTaskSource{}
	}
	src := model.Resolved.Source
	return common.StagingTaskSource{
		Type:        common.StagingSourceType(src.Type),
		HuggingFace: src.HuggingFace,
	}
}

// AnyTaskQueued reports whether the queue contains pending work.
func AnyTaskQueued(queue *common.StagingQueue) bool {
	for _, t := range queue.Tasks {
		if t.Status == common.StagingTaskStatusQueued {
			return true
		}
	}
	return false
}
