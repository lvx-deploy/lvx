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
	"testing"

	"lvx-deploy/internal/deploy/deployment"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/state"
)

func TestBeginKeyJournalPreservesInputAndRetryResources(t *testing.T) {
	input := state.Key{Component: state.ComponentID("key-1"), AWS: &state.KeyAWS{
		SecretARN: "arn:secret", DeployJournal: &state.AWSDeployJournal{
			Operation: state.OperationRotate, Status: state.StatusFailed, Attempt: 2,
			Resources: map[string]state.AWSDeployResource{types.ResourceKeyKeySecret: {ARN: "arn:secret"}},
		},
	}}
	desired := types.Key{ID: "key-1", Plan: types.KeyConfig{Name: "key"}}
	got := beginKeyJournal(input, desired, state.OperationRotate, types.StepAWSKeyDeployStart, "2026-01-01T00:00:00Z")
	if got.AWS.DeployJournal.Attempt != 3 || got.AWS.DeployJournal.Resources[types.ResourceKeyKeySecret].ARN != "arn:secret" {
		t.Fatalf("retry journal lost attempt or resource: %+v", got.AWS.DeployJournal)
	}
	got.AWS.SecretARN = "arn:changed"
	got.AWS.DeployJournal.Resources[types.ResourceKeyKeySecret] = state.AWSDeployResource{ARN: "arn:changed"}
	if input.AWS.SecretARN != "arn:secret" || input.AWS.DeployJournal.Attempt != 2 || input.AWS.DeployJournal.Resources[types.ResourceKeyKeySecret].ARN != "arn:secret" {
		t.Fatal("journal transition mutated its input")
	}
}

func TestApplyKeyJournalEventPreservesInput(t *testing.T) {
	input := state.Key{Component: state.ComponentID("key-1"), AWS: &state.KeyAWS{DeployJournal: &state.AWSDeployJournal{
		Operation: state.OperationRotate, Status: state.StatusRunning,
		Steps:     map[string]state.Step{types.StepAWSKeyDeployStart: {Status: state.StatusSuccess}},
		Resources: map[string]state.AWSDeployResource{types.ResourceKeyKeySecret: {ARN: "arn:secret"}},
	}}}
	event := deployment.StepEvent{StepKey: types.StepAWSKeySecretRotate, Status: state.StatusRunning}
	got := applyKeyJournalEvent(input, state.OperationRotate, event, "2026-01-01T00:00:00Z")
	if got.AWS.DeployJournal.CurrentStep != types.StepAWSKeySecretRotate || got.AWS.DeployJournal.Steps[types.StepAWSKeySecretRotate].Status != state.StatusRunning {
		t.Fatalf("event was not applied: %+v", got.AWS.DeployJournal)
	}
	got.AWS.DeployJournal.Resources[types.ResourceKeyKeySecret] = state.AWSDeployResource{ARN: "arn:changed"}
	if input.AWS.DeployJournal.CurrentStep != "" || len(input.AWS.DeployJournal.Steps) != 1 || input.AWS.DeployJournal.Resources[types.ResourceKeyKeySecret].ARN != "arn:secret" {
		t.Fatal("event transition mutated its input")
	}
}
