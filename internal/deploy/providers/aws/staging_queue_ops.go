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
	"context"
	"time"

	"lvx-deploy/internal/deploy/providers/aws/workers/shared"
	"lvx-deploy/internal/types/common"
)

// queueHasNonTerminalTasks reports whether the queue has any QUEUED or RUNNING tasks.
func queueHasNonTerminalTasks(queue *common.StagingQueue) bool {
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

func stagingTaskPriority(status common.StagingTaskStatus) int {
	switch status {
	case common.StagingTaskStatusRunning:
		return 4
	case common.StagingTaskStatusQueued:
		return 3
	case common.StagingTaskStatusFailed:
		return 2
	case common.StagingTaskStatusCancelled:
		return 1
	default:
		return 0
	}
}

func taskAssetKey(task common.StagingTask) string {
	if task.ImageID != "" {
		return "image:" + task.ImageID
	}
	if task.ModelID != "" {
		return "model:" + task.ModelID
	}
	return ""
}

// dedupeQueueTasks collapses multiple tasks per model/image to a single best candidate.
func dedupeQueueTasks(queue *common.StagingQueue) {
	if queue == nil || len(queue.Tasks) <= 1 {
		return
	}

	best := make(map[string]int, len(queue.Tasks))
	for i, task := range queue.Tasks {
		key := taskAssetKey(task)
		if key == "" {
			continue
		}
		prev, ok := best[key]
		if !ok {
			best[key] = i
			continue
		}
		if stagingTaskPriority(task.Status) > stagingTaskPriority(queue.Tasks[prev].Status) {
			best[key] = i
			continue
		}
		if stagingTaskPriority(task.Status) == stagingTaskPriority(queue.Tasks[prev].Status) {
			if taskUpdatedAt(task).After(taskUpdatedAt(queue.Tasks[prev])) {
				best[key] = i
			}
		}
	}

	kept := make(map[int]struct{}, len(best))
	for _, idx := range best {
		kept[idx] = struct{}{}
	}
	remaining := queue.Tasks[:0]
	for i, task := range queue.Tasks {
		key := taskAssetKey(task)
		if key == "" {
			remaining = append(remaining, task)
			continue
		}
		if _, ok := kept[i]; ok {
			remaining = append(remaining, task)
		}
	}
	queue.Tasks = remaining
}

func taskUpdatedAt(task common.StagingTask) time.Time {
	if task.UpdatedAt != nil {
		return *task.UpdatedAt
	}
	if task.CreatedAt != nil {
		return *task.CreatedAt
	}
	return time.Time{}
}

// pruneSucceededTasks removes terminal SUCCEEDED tasks from the queue.
func pruneSucceededTasks(queue *common.StagingQueue) {
	if queue == nil {
		return
	}
	remaining := queue.Tasks[:0]
	for _, task := range queue.Tasks {
		if task.Status == common.StagingTaskStatusSucceeded {
			continue
		}
		remaining = append(remaining, task)
	}
	queue.Tasks = remaining
}

// failRunningTasksOnDeadWorker marks RUNNING tasks failed when the worker instance is gone.
func failRunningTasksOnDeadWorker(queue *common.StagingQueue, message string) bool {
	if queue == nil {
		return false
	}
	if message == "" {
		message = shared.DeadWorkerRunningTaskMessage
	}
	now := time.Now().UTC()
	changed := false
	for i := range queue.Tasks {
		if queue.Tasks[i].Status != common.StagingTaskStatusRunning {
			continue
		}
		queue.Tasks[i].Status = common.StagingTaskStatusFailed
		queue.Tasks[i].Error = &common.StagingError{
			Message:   message,
			Retryable: true,
		}
		queue.Tasks[i].UpdatedAt = &now
		changed = true
	}
	return changed
}

// reconcileDeadWorkerOnQueue clears a dead worker snapshot and fails any RUNNING tasks.
// Returns true when the queue was mutated.
func (p *Provider) reconcileDeadWorkerOnQueue(
	ctx context.Context,
	queue *common.StagingQueue,
	region string,
) (bool, error) {
	if queue == nil || queue.Worker == nil || queue.Worker.InstanceID == "" {
		return false, nil
	}
	if workerLaunchGraceActive(time.Now().UTC(), queue.Worker) {
		return false, nil
	}

	liveID, err := p.findLiveWorker(ctx, region, queue.Worker.InstanceID)
	if err != nil {
		return false, err
	}
	if liveID != "" {
		return false, nil
	}

	_ = failRunningTasksOnDeadWorker(queue, shared.DeadWorkerRunningTaskMessage)
	queue.Worker = nil
	return true, nil
}

// normalizeActiveStagingQueue dedupes tasks and clears an idle worker snapshot without
// removing succeeded tasks. Ensure/poll paths use this so reconcile can copy terminal
// task metadata into lvx-state.yaml before pruning.
func normalizeActiveStagingQueue(queue *common.StagingQueue) {
	if queue == nil {
		return
	}
	dedupeQueueTasks(queue)
	if !queueHasNonTerminalTasks(queue) {
		queue.Worker = nil
	}
}

func normalizeStagingQueue(queue *common.StagingQueue) {
	if queue == nil {
		return
	}
	normalizeActiveStagingQueue(queue)
	pruneSucceededTasks(queue)
	if !queueHasNonTerminalTasks(queue) {
		queue.Worker = nil
	}
}

// TrimQueueForState returns an active-only snapshot suitable for lvx-state.yaml.
func TrimQueueForState(queue *common.StagingQueue) *common.StagingQueue {
	return trimQueueForState(queue)
}

// trimQueueForState returns an active-only snapshot suitable for lvx-state.yaml.
// Omits SUCCEEDED tasks and nils the worker when no active work remains.
func trimQueueForState(queue *common.StagingQueue) *common.StagingQueue {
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
	if trimmed.Worker != nil && !queueHasNonTerminalTasks(&trimmed) {
		trimmed.Worker = nil
	}
	if trimmed.Worker == nil && len(trimmed.Tasks) == 0 {
		return nil
	}
	return &trimmed
}

func queueForState(queue *common.StagingQueue) common.StagingQueue {
	if trimmed := trimQueueForState(queue); trimmed != nil {
		return *trimmed
	}
	return common.StagingQueue{}
}
