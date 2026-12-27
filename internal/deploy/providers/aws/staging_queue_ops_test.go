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
	"testing"
	"time"

	"lvx-deploy/internal/deploy/providers/aws/workers/shared"
	"lvx-deploy/internal/types/common"
)

func TestReconcileDeadWorkerOnQueueHonorsLaunchGrace(t *testing.T) {
	now := time.Now().UTC()
	provider := &Provider{
		findLiveWorkerFn: func(context.Context, string, string) (string, error) {
			return "", nil
		},
	}
	queue := &common.StagingQueue{
		Worker: &common.StagingWorkerSnapshot{
			InstanceID: "i-eventually-consistent",
			LaunchedAt: &now,
		},
		Tasks: []common.StagingTask{{Status: common.StagingTaskStatusRunning}},
	}

	changed, err := provider.reconcileDeadWorkerOnQueue(context.Background(), queue, "us-west-2")
	if err != nil {
		t.Fatalf("reconcile dead worker: %v", err)
	}
	if changed || queue.Worker == nil || queue.Tasks[0].Status != common.StagingTaskStatusRunning {
		t.Fatalf("recent worker was incorrectly failed: %+v", queue)
	}
}

func TestReconcileDeadWorkerOnQueueFailsRunningTask(t *testing.T) {
	launched := time.Now().UTC().Add(-workerFirstHeartbeatGrace - time.Minute)
	provider := &Provider{
		findLiveWorkerFn: func(context.Context, string, string) (string, error) {
			return "", nil
		},
	}
	queue := &common.StagingQueue{
		Worker: &common.StagingWorkerSnapshot{
			InstanceID: "i-terminated",
			LaunchedAt: &launched,
		},
		Tasks: []common.StagingTask{
			{ID: "tsk-running", Status: common.StagingTaskStatusRunning},
			{ID: "tsk-queued", Status: common.StagingTaskStatusQueued},
		},
	}

	changed, err := provider.reconcileDeadWorkerOnQueue(context.Background(), queue, "us-west-2")
	if err != nil {
		t.Fatalf("reconcile dead worker: %v", err)
	}
	if !changed {
		t.Fatal("expected dead worker reconciliation to mutate the queue")
	}
	if queue.Worker != nil {
		t.Fatalf("worker = %+v, want nil", queue.Worker)
	}
	running := queue.Tasks[0]
	if running.Status != common.StagingTaskStatusFailed {
		t.Fatalf("running task status = %s, want FAILED", running.Status)
	}
	if running.Error == nil || running.Error.Message != shared.DeadWorkerRunningTaskMessage || !running.Error.Retryable {
		t.Fatalf("running task error = %+v", running.Error)
	}
	if queue.Tasks[1].Status != common.StagingTaskStatusQueued {
		t.Fatalf("queued task status = %s, want QUEUED", queue.Tasks[1].Status)
	}
}

func TestReconcileDeadWorkerOnQueueKeepsLiveWorker(t *testing.T) {
	launched := time.Now().UTC().Add(-workerFirstHeartbeatGrace - time.Minute)
	provider := &Provider{
		findLiveWorkerFn: func(_ context.Context, region, instanceID string) (string, error) {
			if region != "us-west-2" || instanceID != "i-running" {
				t.Fatalf("liveness lookup = %s/%s", region, instanceID)
			}
			return instanceID, nil
		},
	}
	queue := &common.StagingQueue{
		Worker: &common.StagingWorkerSnapshot{
			InstanceID: "i-running",
			LaunchedAt: &launched,
		},
		Tasks: []common.StagingTask{{ID: "tsk-running", Status: common.StagingTaskStatusRunning}},
	}

	changed, err := provider.reconcileDeadWorkerOnQueue(context.Background(), queue, "us-west-2")
	if err != nil {
		t.Fatalf("reconcile live worker: %v", err)
	}
	if changed || queue.Worker == nil || queue.Tasks[0].Status != common.StagingTaskStatusRunning {
		t.Fatalf("live worker was incorrectly reconciled: %+v", queue)
	}
}

func TestDedupeQueueTasksKeepsRunningOverSucceeded(t *testing.T) {
	now := time.Now().UTC()
	queue := &common.StagingQueue{
		Tasks: []common.StagingTask{
			{ID: "tsk-old", ModelID: "mdl-a", Status: common.StagingTaskStatusSucceeded, UpdatedAt: &now},
			{ID: "tsk-new", ModelID: "mdl-a", Status: common.StagingTaskStatusRunning, UpdatedAt: &now},
		},
	}
	dedupeQueueTasks(queue)
	if len(queue.Tasks) != 1 {
		t.Fatalf("len = %d", len(queue.Tasks))
	}
	if queue.Tasks[0].ID != "tsk-new" {
		t.Fatalf("got %q", queue.Tasks[0].ID)
	}
}

func TestPruneSucceededTasks(t *testing.T) {
	queue := &common.StagingQueue{
		Tasks: []common.StagingTask{
			{ID: "tsk-1", ModelID: "mdl-a", Status: common.StagingTaskStatusSucceeded},
			{ID: "tsk-2", ModelID: "mdl-b", Status: common.StagingTaskStatusQueued},
		},
	}
	pruneSucceededTasks(queue)
	if len(queue.Tasks) != 1 || queue.Tasks[0].ID != "tsk-2" {
		t.Fatalf("unexpected tasks: %+v", queue.Tasks)
	}
}

func TestFailRunningTasksOnDeadWorker(t *testing.T) {
	queue := &common.StagingQueue{
		Tasks: []common.StagingTask{
			{ID: "tsk-1", Status: common.StagingTaskStatusRunning},
			{ID: "tsk-2", Status: common.StagingTaskStatusQueued},
		},
	}
	if !failRunningTasksOnDeadWorker(queue, "worker gone") {
		t.Fatal("expected change")
	}
	if queue.Tasks[0].Status != common.StagingTaskStatusFailed {
		t.Fatalf("status = %s", queue.Tasks[0].Status)
	}
	if queue.Tasks[1].Status != common.StagingTaskStatusQueued {
		t.Fatalf("queued task should remain queued")
	}
}

func TestTrimQueueForStateOmitsSucceeded(t *testing.T) {
	queue := &common.StagingQueue{
		Worker: &common.StagingWorkerSnapshot{InstanceID: "i-abc"},
		Tasks: []common.StagingTask{
			{ID: "tsk-1", Status: common.StagingTaskStatusSucceeded},
			{ID: "tsk-2", Status: common.StagingTaskStatusQueued},
		},
	}
	trimmed := trimQueueForState(queue)
	if trimmed == nil || len(trimmed.Tasks) != 1 || trimmed.Tasks[0].ID != "tsk-2" {
		t.Fatalf("unexpected trim: %+v", trimmed)
	}
	if trimmed.Worker == nil {
		t.Fatal("expected worker while queued task remains")
	}
}

func TestTrimQueueForStateNilWhenIdle(t *testing.T) {
	queue := &common.StagingQueue{
		Tasks: []common.StagingTask{
			{ID: "tsk-1", Status: common.StagingTaskStatusSucceeded},
		},
	}
	if trimQueueForState(queue) != nil {
		t.Fatal("expected nil idle snapshot")
	}
}

func TestNormalizeActiveStagingQueueKeepsSucceededTasks(t *testing.T) {
	queue := &common.StagingQueue{
		Worker: &common.StagingWorkerSnapshot{InstanceID: "i-abc"},
		Tasks: []common.StagingTask{
			{ID: "tsk-1", ModelID: "mdl-a", Status: common.StagingTaskStatusSucceeded},
		},
	}
	normalizeActiveStagingQueue(queue)
	if len(queue.Tasks) != 1 {
		t.Fatalf("tasks = %+v", queue.Tasks)
	}
	if queue.Worker != nil {
		t.Fatal("expected worker cleared when only succeeded tasks remain")
	}
}

func TestNormalizeStagingQueue(t *testing.T) {
	queue := &common.StagingQueue{
		Worker: &common.StagingWorkerSnapshot{InstanceID: "i-abc"},
		Tasks: []common.StagingTask{
			{ID: "tsk-1", ModelID: "mdl-a", Status: common.StagingTaskStatusSucceeded},
			{ID: "tsk-1-dup", ModelID: "mdl-a", Status: common.StagingTaskStatusSucceeded},
		},
	}
	normalizeStagingQueue(queue)
	if len(queue.Tasks) != 0 {
		t.Fatalf("tasks = %+v", queue.Tasks)
	}
	if queue.Worker != nil {
		t.Fatal("expected worker cleared when idle")
	}
}

func TestQueueHasNonTerminalTasks(t *testing.T) {
	q := &common.StagingQueue{Tasks: []common.StagingTask{{Status: common.StagingTaskStatusQueued}}}
	if !queueHasNonTerminalTasks(q) {
		t.Fatal("expected active work")
	}
}

func TestRequeueStagingTaskForRetry(t *testing.T) {
	started := time.Now().UTC().Add(-time.Minute)
	task := &common.StagingTask{
		Status: common.StagingTaskStatusFailed,
		Phase:  common.StagingPhaseCompleted,
		Error:  &common.StagingError{Message: "boom"},
		Progress: common.StagingProgress{
			Phase:   common.StagingPhaseBooting,
			Percent: 15,
		},
		StartedAt: &started,
	}

	shared.RequeueStagingTaskForRetry(task)

	if task.Status != common.StagingTaskStatusQueued {
		t.Fatalf("status = %s", task.Status)
	}
	if task.Phase != common.StagingPhasePending {
		t.Fatalf("phase = %s", task.Phase)
	}
	if task.Error != nil || task.StartedAt != nil || task.CompletedAt != nil {
		t.Fatalf("task = %+v", task)
	}
	if task.Progress.Phase != "" || task.Progress.Percent != 0 {
		t.Fatalf("progress = %+v", task.Progress)
	}
}
