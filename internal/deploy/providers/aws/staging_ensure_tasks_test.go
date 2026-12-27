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

package aws

import (
	"lvx-deploy/internal/deploy/providers/aws/workers/modelstaging"
	"testing"
	"time"

	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/plan"
)

func TestEnsureModelTasksRequeueFailedWhenEnabled(t *testing.T) {
	started := time.Now().UTC().Add(-time.Minute)
	completed := time.Now().UTC()
	queue := &common.StagingQueue{
		Tasks: []common.StagingTask{{
			ID:      "tsk-1",
			ModelID: "mdl-a",
			Status:  common.StagingTaskStatusFailed,
			Phase:   common.StagingPhaseCompleted,
			Error:   &common.StagingError{Message: "health check timed out"},
			Progress: common.StagingProgress{
				Phase:   common.StagingPhaseBooting,
				Percent: 15,
			},
			StartedAt:   &started,
			CompletedAt: &completed,
		}},
	}
	models := []plan.Model{{Component: plan.ComponentID("mdl-a"), Resolved: &plan.ModelResolution{}}}

	modelstaging.EnsureModelTasks(queue, models, "bucket", true)

	task := queue.Tasks[0]
	if task.Status != common.StagingTaskStatusQueued {
		t.Fatalf("status = %s", task.Status)
	}
	if task.Phase != common.StagingPhasePending {
		t.Fatalf("phase = %s", task.Phase)
	}
	if task.Error != nil {
		t.Fatal("expected error cleared")
	}
	if task.Progress.Phase != "" || task.Progress.Percent != 0 {
		t.Fatalf("progress = %+v", task.Progress)
	}
	if task.StartedAt != nil || task.CompletedAt != nil {
		t.Fatal("expected timestamps cleared")
	}
}

func TestEnsureModelTasksLeavesFailedDuringWatchPoll(t *testing.T) {
	queue := &common.StagingQueue{
		Tasks: []common.StagingTask{{
			ID:      "tsk-1",
			ModelID: "mdl-a",
			Status:  common.StagingTaskStatusFailed,
			Phase:   common.StagingPhaseCompleted,
			Error:   &common.StagingError{Message: "health check timed out"},
			Progress: common.StagingProgress{
				Phase:   common.StagingPhaseBooting,
				Percent: 15,
			},
		}},
	}
	models := []plan.Model{{Component: plan.ComponentID("mdl-a"), Resolved: &plan.ModelResolution{}}}

	modelstaging.EnsureModelTasks(queue, models, "bucket", false)

	task := queue.Tasks[0]
	if task.Status != common.StagingTaskStatusFailed {
		t.Fatalf("status = %s", task.Status)
	}
	if task.Phase != common.StagingPhaseCompleted {
		t.Fatalf("phase = %s", task.Phase)
	}
	if task.Error == nil || task.Error.Message != "health check timed out" {
		t.Fatalf("error = %+v", task.Error)
	}
}
