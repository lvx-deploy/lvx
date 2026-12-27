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
	"errors"
	"testing"

	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/state"
)

func TestFailAssetDeleteJournal_MarksCurrentStepAndPreservesExistingFailure(t *testing.T) {
	j := beginAssetDeleteJournal(nil, state.OperationDelete, types.StepAWSImageDeleteStart, "2026-01-02T03:04:05Z")
	j = recordAssetDeleteStep(j, state.OperationDelete, types.StepAWSImageS3Purge, state.StatusRunning, "", "2026-01-02T03:04:06Z", types.StepAWSImageDeleteComplete)
	j = failAssetDeleteJournal(j, state.OperationDelete, types.StepAWSImageDeleteStart, types.StepAWSImageDeleteComplete, errors.New("purge failed"))
	if j.Status != state.StatusFailed || j.Error != "purge failed" {
		t.Fatalf("journal = %+v", j)
	}
	if step := j.Steps[types.StepAWSImageS3Purge]; step.Status != state.StatusFailed || step.Error != "purge failed" {
		t.Fatalf("current step = %+v", step)
	}

	again := failAssetDeleteJournal(j, state.OperationDelete, types.StepAWSImageDeleteStart, types.StepAWSImageDeleteComplete, errors.New("wrapper error"))
	if again.Error != "purge failed" {
		t.Fatalf("existing provider failure was overwritten: %+v", again)
	}
}

func TestBeginAssetDeleteJournal(t *testing.T) {
	const now = "2026-01-02T03:04:05Z"
	j := beginAssetDeleteJournal(nil, state.OperationDelete, types.StepAWSModelDeleteStart, now)
	if j.Version != 1 || j.Attempt != 1 {
		t.Fatalf("Version=%d Attempt=%d, want 1/1", j.Version, j.Attempt)
	}
	if j.Status != state.StatusRunning || j.Operation != state.OperationDelete {
		t.Fatalf("Status=%q Operation=%q", j.Status, j.Operation)
	}
	if j.CurrentStep != types.StepAWSModelDeleteStart || j.StartedAt != now || j.UpdatedAt != now {
		t.Fatalf("unexpected journal header: %+v", j)
	}
	if len(j.StepOrder) != 1 || j.StepOrder[0] != types.StepAWSModelDeleteStart {
		t.Fatalf("StepOrder = %v", j.StepOrder)
	}
	step := j.Steps[types.StepAWSModelDeleteStart]
	if step.Status != state.StatusRunning || step.StartedAt != now {
		t.Fatalf("start step = %+v", step)
	}
}

func TestBeginAssetDeleteJournal_IncrementsAttemptAfterFailure(t *testing.T) {
	const now = "2026-01-02T03:04:05Z"
	prev := &state.AWSDeployJournal{
		Operation: state.OperationDelete,
		Status:    state.StatusFailed,
		Attempt:   1,
	}
	j := beginAssetDeleteJournal(prev, state.OperationDelete, types.StepAWSModelDeleteStart, now)
	if j.Attempt != 2 {
		t.Fatalf("Attempt = %d, want 2", j.Attempt)
	}
}

func TestBeginAssetDeleteJournal_KeepsAttemptWhileRunning(t *testing.T) {
	const now = "2026-01-02T03:04:05Z"
	prev := &state.AWSDeployJournal{
		Operation: state.OperationDelete,
		Status:    state.StatusRunning,
		Attempt:   3,
	}
	j := beginAssetDeleteJournal(prev, state.OperationDelete, types.StepAWSModelDeleteStart, now)
	if j.Attempt != 3 {
		t.Fatalf("Attempt = %d, want 3", j.Attempt)
	}
}

func TestRecordAssetDeleteStep_Success(t *testing.T) {
	const ts = "2026-01-02T03:04:06Z"
	j := beginAssetDeleteJournal(nil, state.OperationDelete, types.StepAWSModelDeleteStart, "2026-01-02T03:04:05Z")
	j = recordAssetDeleteStep(j, state.OperationDelete, types.StepAWSModelS3Delete, state.StatusSuccess, "", ts, types.StepAWSModelDeleteComplete)

	step := j.Steps[types.StepAWSModelS3Delete]
	if step.Status != state.StatusSuccess || step.CompletedAt != ts {
		t.Fatalf("s3 step = %+v", step)
	}
	if j.Status != state.StatusRunning {
		t.Fatalf("journal Status = %q, want running", j.Status)
	}
}

func TestRecordAssetDeleteStep_FailedMarksJournalFailed(t *testing.T) {
	const ts = "2026-01-02T03:04:07Z"
	j := beginAssetDeleteJournal(nil, state.OperationDelete, types.StepAWSImageDeleteStart, "2026-01-02T03:04:05Z")
	j = recordAssetDeleteStep(j, state.OperationDelete, types.StepAWSImageS3Purge, state.StatusFailed, "boom", ts, types.StepAWSImageDeleteComplete)

	if j.Status != state.StatusFailed || j.Error != "boom" {
		t.Fatalf("journal = Status %q Error %q", j.Status, j.Error)
	}
	step := j.Steps[types.StepAWSImageS3Purge]
	if step.Error != "boom" || step.CompletedAt != ts {
		t.Fatalf("failed step = %+v", step)
	}
}

func TestRecordAssetDeleteStep_SkippedDoesNotOverwriteSuccess(t *testing.T) {
	const ts = "2026-01-02T03:04:08Z"
	j := beginAssetDeleteJournal(nil, state.OperationDelete, types.StepAWSImageDeleteStart, "2026-01-02T03:04:05Z")
	j = recordAssetDeleteStep(j, state.OperationDelete, types.StepAWSImageDeregisterAMI, state.StatusSuccess, "", ts, types.StepAWSImageDeleteComplete)
	j = recordAssetDeleteStep(j, state.OperationDelete, types.StepAWSImageDeregisterAMI, state.StatusSkipped, "", ts+"1", types.StepAWSImageDeleteComplete)

	step := j.Steps[types.StepAWSImageDeregisterAMI]
	if step.Status != state.StatusSuccess {
		t.Fatalf("step Status = %q, want success", step.Status)
	}
}

func TestRecordAssetDeleteStep_DeleteCompleteCompacts(t *testing.T) {
	const ts = "2026-01-02T03:04:09Z"
	j := beginAssetDeleteJournal(nil, state.OperationDelete, types.StepAWSModelDeleteStart, "2026-01-02T03:04:05Z")
	j = recordAssetDeleteStep(j, state.OperationDelete, types.StepAWSModelDeleteComplete, state.StatusSuccess, "", ts, types.StepAWSModelDeleteComplete)
	if j != nil {
		t.Fatalf("expected nil compact delete journal without resources, got %+v", j)
	}
}

func TestRecordAssetDeleteStep_NilJournal(t *testing.T) {
	const ts = "2026-01-02T03:04:09Z"
	j := recordAssetDeleteStep(nil, state.OperationDelete, types.StepAWSModelS3Delete, state.StatusRunning, "", ts, types.StepAWSModelDeleteComplete)
	if j == nil || j.Version != 1 || j.Operation != state.OperationDelete {
		t.Fatalf("unexpected journal: %+v", j)
	}
	if j.Attempt != 1 {
		t.Fatalf("Attempt = %d, want 1 on nil-input path", j.Attempt)
	}
	if len(j.StepOrder) != 1 || j.StepOrder[0] != types.StepAWSModelS3Delete {
		t.Fatalf("StepOrder = %v", j.StepOrder)
	}
}

func TestMarkModelJournalRunning_IncrementsAttemptOnRetry(t *testing.T) {
	o := &Orchestrator{StateProject: testObserved(&types.Project{Assets: types.ProjectAssets{StateModels: []state.Model{{
		Component: state.ComponentIDName("mdl-1", "m"),
		AWS: &state.ModelAWS{
			DeployJournal: &state.AWSDeployJournal{
				Operation: state.OperationDelete,
				Status:    state.StatusFailed,
				Attempt:   1,
			},
		},
	}}}}),
	}
	attachTestWorkspace(o, nil)
	o.markModelJournalRunning(o.StateProject.Models[0], state.OperationDelete, types.StepAWSModelDeleteStart)
	got := o.StateProject.Models[0].AWS.DeployJournal
	if got.Attempt != 2 {
		t.Fatalf("Attempt = %d, want 2", got.Attempt)
	}
}
