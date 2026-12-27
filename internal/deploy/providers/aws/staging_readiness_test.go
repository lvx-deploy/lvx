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
	"errors"
	"fmt"
	"io"
	"testing"
	"time"

	awssdk "github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	smithy "github.com/aws/smithy-go"

	"lvx-deploy/internal/defaults"
	"lvx-deploy/internal/deploy/providers/aws/artifacts"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

type fakeManifestS3 struct {
	ready    map[string]bool
	progress map[string][]byte
}

func (f *fakeManifestS3) GetObject(_ context.Context, params *s3.GetObjectInput, _ ...func(*s3.Options)) (*s3.GetObjectOutput, error) {
	key := awssdk.ToString(params.Key)
	if body, ok := f.progress[key]; ok {
		return &s3.GetObjectOutput{Body: io.NopCloser(bytes.NewReader(body))}, nil
	}
	return nil, &smithy.GenericAPIError{Code: "NoSuchKey"}
}

func (f *fakeManifestS3) PutObject(context.Context, *s3.PutObjectInput, ...func(*s3.Options)) (*s3.PutObjectOutput, error) {
	return nil, errors.New("not implemented")
}

func (f *fakeManifestS3) DeleteObject(context.Context, *s3.DeleteObjectInput, ...func(*s3.Options)) (*s3.DeleteObjectOutput, error) {
	return nil, errors.New("not implemented")
}

func (f *fakeManifestS3) HeadObject(_ context.Context, params *s3.HeadObjectInput, _ ...func(*s3.Options)) (*s3.HeadObjectOutput, error) {
	if f.ready != nil && f.ready[awssdk.ToString(params.Key)] {
		return &s3.HeadObjectOutput{}, nil
	}
	return nil, &smithy.GenericAPIError{Code: "NotFound"}
}

func TestFilterModelsNeedingStagingStateFirst(t *testing.T) {
	p := &Provider{}
	client := &fakeManifestS3{ready: map[string]bool{
		"models/mdl-ready/.lvx-deploy/manifest.json":    true,
		"models/mdl-recovery/.lvx-deploy/manifest.json": true,
		// mdl-integrity-fail: state READY, no manifest
		// mdl-pending: neither
	}}
	models := []plan.Model{
		{Component: plan.ComponentID("mdl-ready"), Resolved: &plan.ModelResolution{}},
		{Component: plan.ComponentID("mdl-integrity-fail"), Resolved: &plan.ModelResolution{}},
		{Component: plan.ComponentID("mdl-recovery"), Resolved: &plan.ModelResolution{}},
		{Component: plan.ComponentID("mdl-pending"), Resolved: &plan.ModelResolution{}},
	}
	stateModels := []state.Model{
		{
			Component: state.ComponentID("mdl-ready"),
			Status:    state.ModelStatusReady,
			Staging: state.ModelStaging{
				Destination: common.StagingDestinationS3{
					URI:         "s3://bucket/models/mdl-ready/",
					ManifestKey: "models/mdl-ready/.lvx-deploy/manifest.json",
				},
			},
		},
		{
			Component: state.ComponentID("mdl-integrity-fail"),
			Status:    state.ModelStatusReady,
			Staging: state.ModelStaging{
				Destination: common.StagingDestinationS3{
					URI:         "s3://bucket/models/mdl-integrity-fail/",
					ManifestKey: "models/mdl-integrity-fail/.lvx-deploy/manifest.json",
				},
			},
		},
		{
			Component: state.ComponentID("mdl-recovery"),
			Status:    state.ModelStatusStaging,
		},
	}
	got, err := p.filterModelsNeedingStaging(context.Background(), client, "bucket", models, stateModels)
	if err != nil {
		t.Fatalf("filterModelsNeedingStaging: %v", err)
	}
	ids := make([]string, len(got))
	for i, m := range got {
		ids[i] = m.ID
	}
	if len(got) != 2 || ids[0] != "mdl-integrity-fail" || ids[1] != "mdl-pending" {
		t.Fatalf("unexpected filter result: %v (want mdl-integrity-fail, mdl-pending)", ids)
	}
}

func TestModelReadyInState(t *testing.T) {
	if modelReadyInState(nil) {
		t.Fatal("nil should not be ready")
	}
	if modelReadyInState(&state.Model{Status: state.ModelStatusReady}) {
		t.Fatal("READY without destination should not be ready")
	}
	if !modelReadyInState(&state.Model{
		Status: state.ModelStatusReady,
		Staging: state.ModelStaging{
			Destination: common.StagingDestinationS3{URI: "s3://b/models/m/"},
		},
	}) {
		t.Fatal("READY with URI should be ready")
	}
}

func TestPromoteReadyQueuedModelTasks(t *testing.T) {
	client := &fakeManifestS3{ready: map[string]bool{
		"models/mdl-a/.lvx-deploy/manifest.json": true,
	}}
	queue := &common.StagingQueue{
		Tasks: []common.StagingTask{{
			ID: "tsk-1", ModelID: "mdl-a", Status: common.StagingTaskStatusQueued,
		}},
	}
	if err := promoteReadyQueuedModelTasks(context.Background(), client, "bucket", queue); err != nil {
		t.Fatalf("promoteReadyQueuedModelTasks: %v", err)
	}
	if queue.Tasks[0].Status != common.StagingTaskStatusSucceeded {
		t.Fatalf("status = %s", queue.Tasks[0].Status)
	}
}

func TestReconcileModelWithoutTaskBackfillsDestination(t *testing.T) {
	modelID := "mdl-a"
	manifestKey := fmt.Sprintf(defaults.S3KeyModelManifest, modelID)
	progressKey := defaults.ModelStagingProgressKey(modelID)
	progressUpdatedAt := time.Date(2026, 7, 13, 4, 56, 40, 0, time.UTC)
	progressBody, err := json.Marshal(common.StagingProgress{
		Phase:     common.StagingPhaseCompleted,
		Percent:   100,
		UpdatedAt: &progressUpdatedAt,
	})
	if err != nil {
		t.Fatalf("marshal progress: %v", err)
	}

	client := &fakeManifestS3{
		ready: map[string]bool{manifestKey: true},
		progress: map[string][]byte{
			progressKey: progressBody,
		},
	}
	p := &Provider{}
	m := &state.Model{Component: state.ComponentID(modelID)}
	now := time.Now().UTC()

	if err := p.reconcileModelWithoutTask(context.Background(), client, artifacts.New(nil, nil), m, "bucket", now); err != nil {
		t.Fatalf("reconcileModelWithoutTask: %v", err)
	}
	if m.Status != state.ModelStatusReady {
		t.Fatalf("status = %s", m.Status)
	}
	if m.Staging.Destination.BucketName != "bucket" {
		t.Fatalf("destination bucket = %q", m.Staging.Destination.BucketName)
	}
	if m.Staging.Destination.ManifestKey != manifestKey {
		t.Fatalf("manifest key = %q", m.Staging.Destination.ManifestKey)
	}
	if m.Staging.QueueURI != modelStagingQueueURI("bucket") {
		t.Fatalf("queue uri = %q", m.Staging.QueueURI)
	}
	if m.Staging.Phase != common.StagingPhaseCompleted {
		t.Fatalf("phase = %s", m.Staging.Phase)
	}
	if m.Staging.CompletedAt == nil || !m.Staging.CompletedAt.Equal(progressUpdatedAt) {
		t.Fatalf("completed_at = %v", m.Staging.CompletedAt)
	}
}

func TestReconcileModelWithoutTaskDemotesReadyMissingManifest(t *testing.T) {
	p := &Provider{}
	client := &fakeManifestS3{ready: map[string]bool{}}
	m := &state.Model{
		Component: state.ComponentID("mdl-gone"),
		Status:    state.ModelStatusReady,
		Staging: state.ModelStaging{
			Destination: common.StagingDestinationS3{
				URI:         "s3://bucket/models/mdl-gone/",
				ManifestKey: "models/mdl-gone/.lvx-deploy/manifest.json",
			},
		},
	}
	now := time.Now().UTC()
	if err := p.reconcileModelWithoutTask(context.Background(), client, artifacts.New(nil, nil), m, "bucket", now); err != nil {
		t.Fatalf("reconcileModelWithoutTask: %v", err)
	}
	if m.Status != state.ModelStatusError {
		t.Fatalf("status = %s, want ERROR", m.Status)
	}
	if m.Staging.Error == nil || !m.Staging.Error.Retryable {
		t.Fatalf("expected retryable staging error, got %+v", m.Staging.Error)
	}
	if m.Staging.Error.Message != "model marked READY but manifest missing" {
		t.Fatalf("error message = %q", m.Staging.Error.Message)
	}
}

func TestReconcileModelWithoutTaskReadyWithManifestNoop(t *testing.T) {
	manifestKey := "models/mdl-ok/.lvx-deploy/manifest.json"
	p := &Provider{}
	client := &fakeManifestS3{ready: map[string]bool{manifestKey: true}}
	m := &state.Model{
		Component: state.ComponentID("mdl-ok"),
		Status:    state.ModelStatusReady,
		Staging: state.ModelStaging{
			Destination: common.StagingDestinationS3{
				URI:         "s3://bucket/models/mdl-ok/",
				ManifestKey: manifestKey,
			},
			Phase: common.StagingPhaseCompleted,
		},
	}
	now := time.Now().UTC()
	if err := p.reconcileModelWithoutTask(context.Background(), client, artifacts.New(nil, nil), m, "bucket", now); err != nil {
		t.Fatalf("reconcileModelWithoutTask: %v", err)
	}
	if m.Status != state.ModelStatusReady {
		t.Fatalf("status = %s, want READY", m.Status)
	}
	if m.Staging.Error != nil {
		t.Fatalf("unexpected error: %+v", m.Staging.Error)
	}
}

func TestApplyModelReadyStateCopiesTaskMetadata(t *testing.T) {
	startedAt := time.Date(2026, 7, 13, 4, 53, 50, 0, time.UTC)
	completedAt := time.Date(2026, 7, 13, 4, 56, 40, 0, time.UTC)
	task := &common.StagingTask{
		ID:          "tsk-abc",
		Phase:       common.StagingPhaseCompleted,
		StartedAt:   &startedAt,
		CompletedAt: &completedAt,
		Destination: common.StagingTaskDestination{
			Type: common.StagingDestinationTypeS3,
			S3: &common.StagingDestinationS3{
				BucketName:  "bucket",
				Prefix:      "models/mdl-a/",
				URI:         "s3://bucket/models/mdl-a/",
				ManifestKey: "models/mdl-a/.lvx-deploy/manifest.json",
				ProgressKey: defaults.ModelStagingProgressKey("mdl-a"),
			},
		},
	}
	m := &state.Model{Component: state.ComponentID("mdl-a")}
	now := time.Now().UTC()

	applyModelReadyState(m, task, "bucket", nil, now)

	if m.Staging.TaskID != "tsk-abc" {
		t.Fatalf("task_id = %q", m.Staging.TaskID)
	}
	if m.Staging.StartedAt == nil || !m.Staging.StartedAt.Equal(startedAt) {
		t.Fatalf("started_at = %v", m.Staging.StartedAt)
	}
	if m.Staging.CompletedAt == nil || !m.Staging.CompletedAt.Equal(completedAt) {
		t.Fatalf("completed_at = %v", m.Staging.CompletedAt)
	}
}
