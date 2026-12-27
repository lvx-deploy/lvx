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

package shared

import (
	"time"

	"lvx-deploy/internal/types/common"
)

// DeadWorkerRunningTaskMessage is used when a worker terminates while processing a task.
const DeadWorkerRunningTaskMessage = "worker terminated before completing task"

// RequeueStagingTaskForRetry resets a failed or cancelled task for a new attempt.
func RequeueStagingTaskForRetry(task *common.StagingTask) {
	now := time.Now().UTC()
	task.Status = common.StagingTaskStatusQueued
	task.Phase = common.StagingPhasePending
	task.Error = nil
	task.Progress = common.StagingProgress{}
	task.StartedAt = nil
	task.CompletedAt = nil
	task.UpdatedAt = &now
}
