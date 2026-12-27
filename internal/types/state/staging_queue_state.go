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

import "lvx-deploy/internal/types/common"

// StagingWorkersIdle reports whether no model staging queue snapshot belongs in state.
func (w StagingWorkers) Idle() bool {
	return stagingQueueSnapshotEmpty(w.ModelStaging)
}

func stagingQueueSnapshotEmpty(q common.StagingQueue) bool {
	if q.Worker != nil || len(q.Tasks) > 0 {
		return false
	}
	return q.ID == "" && q.Type == "" && q.Version == 0
}

// TrimStagingQueueForState returns an active-only queue snapshot for lvx-state.yaml.
func TrimStagingQueueForState(queue *common.StagingQueue) common.StagingQueue {
	if trimmed := trimStagingQueueForState(queue); trimmed != nil {
		return *trimmed
	}
	return common.StagingQueue{}
}

func trimStagingQueueForState(queue *common.StagingQueue) *common.StagingQueue {
	if queue == nil {
		return nil
	}
	trimmed := *queue
	trimmed.Tasks = nil
	for _, task := range queue.Tasks {
		if !isStagingTaskTerminal(task.Status) {
			trimmed.Tasks = append(trimmed.Tasks, task)
		}
	}
	if trimmed.Worker != nil && !stagingQueueHasActiveWork(&trimmed) {
		trimmed.Worker = nil
	}
	if trimmed.Worker == nil && len(trimmed.Tasks) == 0 {
		return nil
	}
	return &trimmed
}

func isStagingTaskTerminal(status common.StagingTaskStatus) bool {
	switch status {
	case common.StagingTaskStatusSucceeded,
		common.StagingTaskStatusFailed,
		common.StagingTaskStatusCancelled:
		return true
	default:
		return false
	}
}

// SetModelStagingQueue stores an active-only model staging queue snapshot.
func (w *StagingWorkers) SetModelStagingQueue(queue *common.StagingQueue) {
	w.ModelStaging = TrimStagingQueueForState(queue)
}

// PurgeModelStagingTask removes completed queue entries for the given model ID.
func (w *StagingWorkers) PurgeModelStagingTask(modelID string) {
	w.ModelStaging.Tasks = purgeStagingTasks(w.ModelStaging.Tasks, func(task common.StagingTask) bool {
		return task.ModelID == modelID
	})
}

func purgeStagingTasks(tasks []common.StagingTask, drop func(common.StagingTask) bool) []common.StagingTask {
	remaining := tasks[:0]
	for _, task := range tasks {
		if !drop(task) {
			remaining = append(remaining, task)
		}
	}
	return remaining
}
