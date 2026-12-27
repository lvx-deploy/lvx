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

package state

import (
	"strings"

	"lvx-deploy/internal/types/common"
)

// HasActiveStagingWorkers reports whether any ephemeral staging/build worker or
// non-terminal queue task is recorded in state.
func (w StagingWorkers) HasActiveStagingWorkers() bool {
	for _, queue := range []common.StagingQueue{w.ModelStaging} {
		if stagingQueueHasActiveWork(&queue) {
			return true
		}
	}
	return false
}

// HasActiveImageBuildWorkers reports whether any image has an active build.
func HasActiveImageBuildWorkers(images []Image) bool {
	for _, si := range images {
		if ImageBuildActive(si) {
			return true
		}
	}
	return false
}

func stagingQueueHasActiveWork(queue *common.StagingQueue) bool {
	if queue == nil {
		return false
	}
	if workerInstanceActive(queue.Worker) {
		return true
	}
	for _, task := range queue.Tasks {
		switch task.Status {
		case common.StagingTaskStatusQueued, common.StagingTaskStatusRunning:
			return true
		default:
		}
	}
	return false
}

func workerInstanceActive(worker *common.StagingWorkerSnapshot) bool {
	if worker == nil || strings.TrimSpace(worker.InstanceID) == "" {
		return false
	}
	switch worker.Status {
	case common.StagingWorkerStatusRunning, common.StagingWorkerStatusStopping:
		return true
	case common.StagingWorkerStatusIdle, common.StagingWorkerStatusStopped, common.StagingWorkerStatusError:
		return false
	default:
		return true
	}
}
