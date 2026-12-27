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
	"bytes"
	"context"
	"encoding/json"
	"io"
	"testing"
	"time"

	awssdk "github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	smithy "github.com/aws/smithy-go"

	"lvx-deploy/internal/deploy"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/state"
)

func TestCancelQueueTasksForAssets_QueuedOnly(t *testing.T) {
	now := time.Date(2026, 8, 15, 12, 0, 0, 0, time.UTC)
	queue := &common.StagingQueue{
		Worker: &common.StagingWorkerSnapshot{InstanceID: "i-shared"},
		Tasks: []common.StagingTask{
			{ID: "tsk-1", ModelID: "mdl-a", Status: common.StagingTaskStatusRunning},
			{ID: "tsk-2", ModelID: "mdl-b", Status: common.StagingTaskStatusQueued},
		},
	}

	want := map[string]struct{}{"mdl-b": {}}
	cancelledSet := make(map[string]struct{})
	var anyRunningCancelled bool
	changed := false
	for i := range queue.Tasks {
		assetID := queueAssetID(&queue.Tasks[i], common.ComponentKindModel)
		if _, ok := want[assetID]; !ok {
			continue
		}
		switch queue.Tasks[i].Status {
		case common.StagingTaskStatusQueued, common.StagingTaskStatusRunning:
			if queue.Tasks[i].Status == common.StagingTaskStatusRunning {
				anyRunningCancelled = true
			}
			markStagingTaskCancelled(&queue.Tasks[i], stagingUserCancelMessage, now)
			cancelledSet[assetID] = struct{}{}
			changed = true
		}
	}

	if !changed {
		t.Fatal("expected queue mutation")
	}
	if anyRunningCancelled {
		t.Fatal("expected queued-only cancel")
	}
	if queue.Worker == nil || queue.Worker.InstanceID != "i-shared" {
		t.Fatalf("worker = %#v, want unchanged shared worker", queue.Worker)
	}
	if queue.Tasks[0].Status != common.StagingTaskStatusRunning {
		t.Fatalf("running task status = %q", queue.Tasks[0].Status)
	}
	if queue.Tasks[1].Status != common.StagingTaskStatusCancelled {
		t.Fatalf("queued task status = %q", queue.Tasks[1].Status)
	}
}

func TestCancelQueueTasksForAssets_RunningBatch(t *testing.T) {
	now := time.Date(2026, 8, 15, 12, 0, 0, 0, time.UTC)
	queue := &common.StagingQueue{
		Worker: &common.StagingWorkerSnapshot{InstanceID: "i-shared"},
		Tasks: []common.StagingTask{
			{ID: "tsk-1", ModelID: "mdl-a", Status: common.StagingTaskStatusRunning},
			{ID: "tsk-2", ModelID: "mdl-b", Status: common.StagingTaskStatusQueued},
		},
	}

	want := map[string]struct{}{"mdl-a": {}, "mdl-b": {}}
	cancelledSet := make(map[string]struct{})
	var anyRunningCancelled bool
	for i := range queue.Tasks {
		assetID := queueAssetID(&queue.Tasks[i], common.ComponentKindModel)
		if _, ok := want[assetID]; !ok {
			continue
		}
		switch queue.Tasks[i].Status {
		case common.StagingTaskStatusQueued, common.StagingTaskStatusRunning:
			if queue.Tasks[i].Status == common.StagingTaskStatusRunning {
				anyRunningCancelled = true
			}
			markStagingTaskCancelled(&queue.Tasks[i], stagingUserCancelMessage, now)
			cancelledSet[assetID] = struct{}{}
		}
	}

	if !anyRunningCancelled {
		t.Fatal("expected running task in batch")
	}
	if len(cancelledSet) != 2 {
		t.Fatalf("cancelled = %#v", cancelledSet)
	}
	if countRemainingQueuedTasks(queue, common.ComponentKindModel, cancelledSet) != 0 {
		t.Fatal("expected no remaining queued tasks outside cancelled set")
	}
}

func TestCountRemainingQueuedTasks(t *testing.T) {
	queue := &common.StagingQueue{
		Tasks: []common.StagingTask{
			{ModelID: "mdl-a", Status: common.StagingTaskStatusQueued},
			{ModelID: "mdl-b", Status: common.StagingTaskStatusQueued},
			{ModelID: "mdl-c", Status: common.StagingTaskStatusRunning},
		},
	}
	cancelled := map[string]struct{}{"mdl-a": {}}
	if got := countRemainingQueuedTasks(queue, common.ComponentKindModel, cancelled); got != 1 {
		t.Fatalf("remaining queued = %d, want 1", got)
	}
}

type conflictOnceQueueS3 struct {
	queue    common.StagingQueue
	getCalls int
	putCalls int
}

func (m *conflictOnceQueueS3) GetObject(context.Context, *s3.GetObjectInput, ...func(*s3.Options)) (*s3.GetObjectOutput, error) {
	m.getCalls++
	body, err := json.Marshal(m.queue)
	if err != nil {
		return nil, err
	}
	return &s3.GetObjectOutput{
		Body: io.NopCloser(bytes.NewReader(body)),
		ETag: awssdk.String("etag-current"),
	}, nil
}

func (m *conflictOnceQueueS3) PutObject(_ context.Context, input *s3.PutObjectInput, _ ...func(*s3.Options)) (*s3.PutObjectOutput, error) {
	m.putCalls++
	if m.putCalls == 1 {
		return nil, &smithy.GenericAPIError{Code: "PreconditionFailed", Message: "conflict"}
	}
	body, err := io.ReadAll(input.Body)
	if err != nil {
		return nil, err
	}
	m.queue = common.StagingQueue{}
	if err := json.Unmarshal(body, &m.queue); err != nil {
		return nil, err
	}
	return &s3.PutObjectOutput{ETag: awssdk.String("etag-updated")}, nil
}

func (m *conflictOnceQueueS3) DeleteObject(context.Context, *s3.DeleteObjectInput, ...func(*s3.Options)) (*s3.DeleteObjectOutput, error) {
	return &s3.DeleteObjectOutput{}, nil
}

func TestCancelQueueStagingBatch_RetriesWriteConflict(t *testing.T) {
	client := &conflictOnceQueueS3{queue: common.StagingQueue{
		Worker: &common.StagingWorkerSnapshot{InstanceID: "i-worker"},
		Tasks: []common.StagingTask{{
			ID:      "tsk-1",
			ModelID: "mdl-a",
			Status:  common.StagingTaskStatusRunning,
		}},
	}}
	outcomes, workerID, _, err := (&Provider{}).cancelQueueStagingBatch(
		context.Background(), client, "bucket", "queue.json", common.ComponentKindModel,
		[]string{"mdl-a"}, stagingUserCancelMessage, time.Now().UTC(),
	)
	if err != nil {
		t.Fatal(err)
	}
	if client.getCalls != 2 || client.putCalls != 2 {
		t.Fatalf("calls = get %d, put %d; want 2 each", client.getCalls, client.putCalls)
	}
	if workerID != "i-worker" {
		t.Fatalf("workerID = %q, want i-worker", workerID)
	}
	if len(outcomes) != 1 || outcomes[0].Result != deploy.StagingCancelOutcomeCancelled {
		t.Fatalf("outcomes = %+v", outcomes)
	}
	if client.queue.Tasks[0].Status != common.StagingTaskStatusCancelled || client.queue.Worker != nil {
		t.Fatalf("queue after cancel = %+v", client.queue)
	}
}

func TestCancelAllNonTerminalQueueTasks(t *testing.T) {
	now := time.Now().UTC()
	queue := &common.StagingQueue{
		Tasks: []common.StagingTask{
			{Status: common.StagingTaskStatusQueued},
			{Status: common.StagingTaskStatusSucceeded},
		},
	}
	if !cancelAllNonTerminalQueueTasks(queue, stagingUserCancelMessage, now) {
		t.Fatal("expected change")
	}
	if queue.Tasks[0].Status != common.StagingTaskStatusCancelled {
		t.Fatalf("status = %q", queue.Tasks[0].Status)
	}
}

type missingBuildTaskS3 struct{}

func (missingBuildTaskS3) GetObject(context.Context, *s3.GetObjectInput, ...func(*s3.Options)) (*s3.GetObjectOutput, error) {
	return nil, &smithy.GenericAPIError{Code: "NoSuchKey", Message: "missing"}
}

func (missingBuildTaskS3) PutObject(context.Context, *s3.PutObjectInput, ...func(*s3.Options)) (*s3.PutObjectOutput, error) {
	return &s3.PutObjectOutput{}, nil
}

func (missingBuildTaskS3) DeleteObject(context.Context, *s3.DeleteObjectInput, ...func(*s3.Options)) (*s3.DeleteObjectOutput, error) {
	return &s3.DeleteObjectOutput{}, nil
}

func TestCancelImageBuildStaging_IdleBuilding(t *testing.T) {
	now := time.Date(2026, 10, 26, 2, 0, 0, 0, time.UTC)
	stateProj := &state.Project{
		Images: []state.Image{{
			Component: state.ComponentID("img-idle"),
			Status:    state.ImageStatusBuilding,
		}},
	}
	outcome, workerID, err := (&Provider{}).cancelImageBuildStaging(
		context.Background(), missingBuildTaskS3{}, "bucket", stateProj, "img-idle", stagingUserCancelMessage, now,
	)
	if err != nil {
		t.Fatal(err)
	}
	if workerID != "" {
		t.Fatalf("worker = %q", workerID)
	}
	if outcome.Result != deploy.StagingCancelOutcomeCancelled || outcome.Message != idleImageBuildCancelMessage {
		t.Fatalf("outcome = %+v", outcome)
	}
	img := stateProj.Images[0]
	if img.Status != state.ImageStatusError || img.Build.Status != common.StagingTaskStatusCancelled {
		t.Fatalf("image = %+v", img)
	}
	if img.Build.Error == nil || img.Build.Error.Message != idleImageBuildCancelMessage {
		t.Fatalf("error = %+v", img.Build.Error)
	}
}
