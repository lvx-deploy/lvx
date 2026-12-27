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
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/state"
)

// stagingQueueForState returns an active-only queue snapshot for lvx-state.yaml.
func stagingQueueForState(queue *common.StagingQueue) common.StagingQueue {
	return state.TrimStagingQueueForState(queue)
}

func stagingQueueHasActiveWork(queue *common.StagingQueue) bool {
	if queue == nil {
		return false
	}
	for _, t := range queue.Tasks {
		switch t.Status {
		case common.StagingTaskStatusQueued, common.StagingTaskStatusRunning:
			return true
		default:
		}
	}
	return false
}
