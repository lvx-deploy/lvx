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
	"lvx-deploy/internal/deploy/providers/aws/workers/shared"
	"testing"

	"lvx-deploy/internal/defaults"
	"lvx-deploy/internal/types/common"
)

func TestRemoveModelStagingQueueTasksDeletesEmptyQueueAndHeartbeat(t *testing.T) {
	client := newReclaimFakeS3()
	queueID := "wkr-prj-1"
	workerID := "wkr-prj-1"
	queueKey := defaults.S3KeyModelStagingQueue
	hbQueue := defaults.ModelWorkerHeartbeatKey(queueID)
	hbWorker := defaults.ModelWorkerHeartbeatKey(workerID)

	client.putJSON(queueKey, &common.StagingQueue{
		ID:   queueID,
		Type: common.StagingTaskTypeModel,
		Worker: &common.StagingWorkerSnapshot{
			ID: workerID,
		},
		Tasks: []common.StagingTask{{
			ID:      "tsk-1",
			ModelID: "mdl-1",
			Status:  common.StagingTaskStatusSucceeded,
		}},
	})
	client.objects[hbQueue] = []byte(`{}`)
	client.objects[hbWorker] = []byte(`{}`)

	if err := removeModelStagingQueueTasks(context.Background(), client, "bucket", "mdl-1"); err != nil {
		t.Fatalf("removeModelStagingQueueTasks: %v", err)
	}
	if _, ok := client.objects[queueKey]; ok {
		t.Fatal("expected empty model staging queue object deleted")
	}
	if _, ok := client.objects[hbQueue]; ok {
		t.Fatal("expected model worker heartbeat deleted")
	}
}

func TestRemoveModelStagingQueueTasksKeepsQueueWhenOthersRemain(t *testing.T) {
	client := newReclaimFakeS3()
	queueKey := defaults.S3KeyModelStagingQueue
	client.putJSON(queueKey, &common.StagingQueue{
		ID:   "wkr-prj-1",
		Type: common.StagingTaskTypeModel,
		Tasks: []common.StagingTask{
			{ID: "tsk-1", ModelID: "mdl-1", Status: common.StagingTaskStatusSucceeded},
			{ID: "tsk-2", ModelID: "mdl-2", Status: common.StagingTaskStatusQueued},
		},
	})

	if err := removeModelStagingQueueTasks(context.Background(), client, "bucket", "mdl-1"); err != nil {
		t.Fatalf("removeModelStagingQueueTasks: %v", err)
	}
	queue, _, err := shared.ReadQueue(context.Background(), client, "bucket", queueKey)
	if err != nil {
		t.Fatalf("shared.ReadQueue: %v", err)
	}
	if queue == nil || len(queue.Tasks) != 1 || queue.Tasks[0].ModelID != "mdl-2" {
		t.Fatalf("expected mdl-2 to remain, got %+v", queue)
	}
}

func TestRemoveModelStagingQueueTasksDeletesAlreadyEmptyQueue(t *testing.T) {
	client := newReclaimFakeS3()
	queueKey := defaults.S3KeyModelStagingQueue
	client.putJSON(queueKey, &common.StagingQueue{
		ID:    "wkr-prj-1",
		Type:  common.StagingTaskTypeModel,
		Tasks: []common.StagingTask{},
	})

	if err := removeModelStagingQueueTasks(context.Background(), client, "bucket", "mdl-missing"); err != nil {
		t.Fatalf("removeModelStagingQueueTasks: %v", err)
	}
	if _, ok := client.objects[queueKey]; ok {
		t.Fatal("expected stray empty queue deleted")
	}
}
