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
	"lvx-deploy/internal/deploy/deployment"
	"lvx-deploy/internal/statejournal"
	"testing"

	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/state"
)

func TestCompactJournal_Nil(t *testing.T) {
	if statejournal.Compact(nil) != nil {
		t.Fatal("expected nil")
	}
}

func TestCompactJournal_FailedUnchanged(t *testing.T) {
	j := &state.AWSDeployJournal{
		Status: state.StatusFailed,
		Error:  "boom",
		Steps: map[string]state.Step{
			"aws.service.iam.create": {Status: state.StatusFailed},
		},
	}
	got := statejournal.Compact(j)
	if got != j {
		t.Fatal("expected same pointer for failed journal")
	}
	if len(got.Steps) != 1 {
		t.Fatalf("steps = %d", len(got.Steps))
	}
}

func TestCompactJournal_SuccessStripsSteps(t *testing.T) {
	j := &state.AWSDeployJournal{
		Version:     1,
		Operation:   state.OperationCreate,
		Status:      state.StatusSuccess,
		Attempt:     2,
		CurrentStep: "aws.service.ec2.create_asg",
		StartedAt:   "2026-03-01T00:00:00Z",
		CompletedAt: "2026-03-01T00:05:00Z",
		StepOrder:   []string{"aws.service.iam.create"},
		Steps: map[string]state.Step{
			"aws.service.iam.create": {Status: state.StatusSuccess},
		},
		Resources: map[string]state.AWSDeployResource{
			types.ResourceKeyServiceIAMRole: {ARN: "arn:role"},
		},
	}

	got := statejournal.Compact(j)
	if got == j {
		t.Fatal("expected new compact journal")
	}
	if !statejournal.IsCompact(got) {
		t.Fatalf("not compact: %+v", got)
	}
	if got.Resources[types.ResourceKeyServiceIAMRole].ARN != "arn:role" {
		t.Fatalf("resources = %+v", got.Resources)
	}
	if got.Operation != state.OperationCreate || got.CompletedAt != j.CompletedAt {
		t.Fatalf("summary = %+v", got)
	}
}

func TestCompactJournal_DeleteSuccessEmptyResourcesNil(t *testing.T) {
	j := &state.AWSDeployJournal{
		Operation:   state.OperationDelete,
		Status:      state.StatusSuccess,
		CompletedAt: "2026-03-01T00:05:00Z",
		Steps: map[string]state.Step{
			"aws.service.delete.complete": {Status: state.StatusSuccess},
		},
	}
	if got := statejournal.Compact(j); got != nil {
		t.Fatalf("expected nil, got %+v", got)
	}
}

func TestCompactJournal_ResourcesCopied(t *testing.T) {
	j := &state.AWSDeployJournal{
		Status: state.StatusSuccess,
		Steps: map[string]state.Step{
			"step": {Status: state.StatusSuccess},
		},
		Resources: map[string]state.AWSDeployResource{
			types.ResourceKeyServiceTG: {ARN: "arn:tg"},
		},
	}
	got := statejournal.Compact(j)
	got.Resources[types.ResourceKeyServiceTG] = state.AWSDeployResource{ARN: "mutated"}
	if j.Resources[types.ResourceKeyServiceTG].ARN != "arn:tg" {
		t.Fatal("compact journal must copy resources map")
	}
}

func TestShouldCompactJournal_SuccessActive(t *testing.T) {
	j := &state.AWSDeployJournal{
		Status: state.StatusSuccess,
		Steps:  map[string]state.Step{"step": {Status: state.StatusSuccess}},
	}
	if !statejournal.ShouldCompact(j, string(state.ServiceStatusActive)) {
		t.Fatal("expected compact eligible")
	}
}

func TestShouldCompactJournal_BlockedWhileDeploying(t *testing.T) {
	j := &state.AWSDeployJournal{
		Status: state.StatusSuccess,
		Steps:  map[string]state.Step{"step": {Status: state.StatusSuccess}},
	}
	if statejournal.ShouldCompact(j, string(state.ServiceStatusDeploying)) {
		t.Fatal("expected blocked while DEPLOYING")
	}
}

func TestShouldCompactJournal_Failed(t *testing.T) {
	j := &state.AWSDeployJournal{
		Status: state.StatusFailed,
		Steps:  map[string]state.Step{"step": {Status: state.StatusFailed}},
	}
	if statejournal.ShouldCompact(j, "") {
		t.Fatal("expected not eligible for failed journal")
	}
}

func TestShouldCompactJournal_AlreadyCompact(t *testing.T) {
	j := &state.AWSDeployJournal{
		Version:   1,
		Operation: state.OperationCreate,
		Status:    state.StatusSuccess,
		Resources: map[string]state.AWSDeployResource{
			types.ResourceKeyServiceTG: {ARN: "arn:tg"},
		},
	}
	if !statejournal.IsCompact(j) {
		t.Fatal("fixture should be compact")
	}
	if statejournal.ShouldCompact(j, "") {
		t.Fatal("expected already-compact journal to be ineligible")
	}
}

func TestFinalizeCreateCompleteJournal_SkipsDeleteComplete(t *testing.T) {
	j := &state.AWSDeployJournal{
		Status: state.StatusSuccess,
		Steps: map[string]state.Step{
			types.StepAWSDeployComplete: {Status: state.StatusSuccess},
		},
		Resources: map[string]state.AWSDeployResource{
			types.ResourceKeyVPC: {ID: "vpc-1"},
		},
	}
	got := finalizeCreateCompleteJournal(
		j,
		string(state.NetworkStatusReady),
		state.OperationDelete,
		types.StepAWSDeployComplete,
		types.StepAWSDeleteComplete,
		state.StatusSuccess,
	)
	if got != j || len(got.Steps) != 1 {
		t.Fatalf("create finalize must not compact delete ops: %+v", got)
	}
}

func TestFinalizeDeleteCompleteJournal_CompectsSuccess(t *testing.T) {
	j := &state.AWSDeployJournal{
		Operation: state.OperationDelete,
		Status:    state.StatusSuccess,
		Steps: map[string]state.Step{
			types.StepAWSServiceDeleteComplete: {Status: state.StatusSuccess},
		},
		Resources: map[string]state.AWSDeployResource{
			types.ResourceKeyServiceSG: {ID: "sg-1"},
		},
	}
	got := finalizeDeleteCompleteJournal(
		j,
		state.OperationDelete,
		types.StepAWSServiceDeleteComplete,
		types.StepAWSServiceDeleteComplete,
		state.StatusSuccess,
	)
	if !statejournal.IsCompact(got) {
		t.Fatalf("expected compact journal, got %+v", got)
	}
	if got.Resources[types.ResourceKeyServiceSG].ID != "sg-1" {
		t.Fatalf("resources = %+v", got.Resources)
	}
}

func TestFinalizeDeleteCompleteJournal_EmptyResourcesNil(t *testing.T) {
	j := &state.AWSDeployJournal{
		Operation: state.OperationDelete,
		Status:    state.StatusSuccess,
		Steps: map[string]state.Step{
			types.StepAWSServiceDeleteComplete: {Status: state.StatusSuccess},
		},
	}
	if got := finalizeDeleteCompleteJournal(
		j,
		state.OperationDelete,
		types.StepAWSServiceDeleteComplete,
		types.StepAWSServiceDeleteComplete,
		state.StatusSuccess,
	); got != nil {
		t.Fatalf("expected nil journal, got %+v", got)
	}
}

func TestRecordServiceStepEventDeleteCompleteCompacts(t *testing.T) {
	project := testObserved(&types.Project{
		Services: []types.Service{{
			ID: "srv-1",
			State: types.ServiceState{
				Status: state.ServiceStatusDeleting,
			},
		}},
	})
	writer := NewJournalWriter(project)
	writer.MarkServiceRunning(observedServiceRuntime(project.Services[0]), state.OperationDelete, types.StepAWSServiceDeleteStart)

	journal := project.Services[0].AWS.DeployJournal
	journal.Resources = map[string]state.AWSDeployResource{
		types.ResourceKeyServiceSG: {ID: "sg-1"},
	}
	project.Services[0].AWS.DeployJournal = journal

	err := writer.RecordServiceStepEvent("srv-1", state.OperationDelete, deployment.StepEvent{
		StepKey: types.StepAWSServiceDeleteComplete,
		Status:  state.StatusSuccess,
	})
	if err != nil {
		t.Fatalf("RecordServiceStepEvent: %v", err)
	}

	got := project.Services[0].AWS.DeployJournal
	if !statejournal.IsCompact(got) {
		t.Fatalf("expected compact journal, got %+v", got)
	}
}

func TestRecordNetworkStepEventDeployCompleteCompacts(t *testing.T) {
	project := testObserved(&types.Project{
		Network: &types.Network{
			State: types.NetworkState{
				Status: types.NetworkStatusReady,
			},
		},
	})
	writer := NewJournalWriter(project)
	writer.MarkRunning(nil, state.OperationCreate, types.StepAWSCreateVPC)

	journal := project.Network.AWS.DeployJournal
	journal.Resources = map[string]state.AWSDeployResource{
		types.ResourceKeyVPC: {ID: "vpc-1"},
	}
	project.Network.AWS.DeployJournal = journal

	err := writer.RecordStepEvent("", state.OperationCreate, deployment.StepEvent{
		StepKey: types.StepAWSDeployComplete,
		Status:  state.StatusSuccess,
	})
	if err != nil {
		t.Fatalf("RecordStepEvent: %v", err)
	}

	got := project.Network.AWS.DeployJournal
	if !statejournal.IsCompact(got) {
		t.Fatalf("expected compact journal, got %+v", got)
	}
	if got.Resources[types.ResourceKeyVPC].ID != "vpc-1" {
		t.Fatalf("resources = %+v", got.Resources)
	}
}

func TestRecordKeyStepEventDeployCompleteCompacts(t *testing.T) {
	project := testObserved(&types.Project{
		Keys: []types.Key{{
			ID: "key-1",
			State: state.Key{
				Status: state.KeyStatusActive,
				AWS:    &state.KeyAWS{},
			},
		}},
	})
	writer := NewJournalWriter(project)
	writer.MarkKeyRunning(types.Key{ID: project.Keys[0].ID, State: project.Keys[0]}, state.OperationCreate, types.StepAWSKeyDeployStart)

	journal := project.Keys[0].AWS.DeployJournal
	journal.Resources = map[string]state.AWSDeployResource{
		types.ResourceKeyKeySecret: {ARN: "arn:secret"},
	}
	project.Keys[0].AWS.DeployJournal = journal

	err := writer.RecordKeyStepEvent("key-1", state.OperationCreate, deployment.StepEvent{
		StepKey: types.StepAWSKeyDeployComplete,
		Status:  state.StatusSuccess,
	})
	if err != nil {
		t.Fatalf("RecordKeyStepEvent: %v", err)
	}

	got := project.Keys[0].AWS.DeployJournal
	if !statejournal.IsCompact(got) {
		t.Fatalf("expected compact journal, got %+v", got)
	}
}

func TestCompactJournal_Idempotent(t *testing.T) {
	j := &state.AWSDeployJournal{
		Version:     1,
		Operation:   state.OperationCreate,
		Status:      state.StatusSuccess,
		CompletedAt: "2026-03-01T00:05:00Z",
		Resources: map[string]state.AWSDeployResource{
			types.ResourceKeyServiceTG: {ARN: "arn:tg"},
		},
	}
	first := statejournal.Compact(j)
	second := statejournal.Compact(first)
	if !statejournal.IsCompact(second) {
		t.Fatalf("second = %+v", second)
	}
	if second.Resources[types.ResourceKeyServiceTG].ARN != "arn:tg" {
		t.Fatalf("resources = %+v", second.Resources)
	}
}
