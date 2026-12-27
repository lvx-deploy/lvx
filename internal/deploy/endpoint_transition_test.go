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

func TestEndpointJournalTransitionsKeepInputIsolated(t *testing.T) {
	input := state.Endpoint{AWS: &state.EndpointAWS{DeployJournal: &state.AWSDeployJournal{
		Operation: state.OperationRepair, Status: state.StatusFailed, Attempt: 2,
		Resources: map[string]state.AWSDeployResource{"listener": {ARN: "arn:listener"}},
	}}}
	begun := beginEndpointJournal(input, state.OperationRepair, types.StepAWSEndpointDeployStart, "start")
	if begun.AWS.DeployJournal.Attempt != 3 || begun.AWS.DeployJournal.Resources["listener"].ARN != "arn:listener" {
		t.Fatalf("retry lost attempt or resources: %+v", begun.AWS.DeployJournal)
	}
	progress := applyEndpointJournalEvent(begun, state.OperationRepair, deployment.StepEvent{
		StepKey: types.StepAWSEndpointDNSVerify, Status: state.StatusProgress,
	}, "progress")
	if progress.AWS.DeployJournal.Steps[types.StepAWSEndpointDNSVerify].Status != state.StatusRunning {
		t.Fatalf("progress did not update the step: %+v", progress.AWS.DeployJournal)
	}
	progress.AWS.DeployJournal.Resources["listener"] = state.AWSDeployResource{ARN: "changed"}
	if input.AWS.DeployJournal.Attempt != 2 || input.AWS.DeployJournal.Resources["listener"].ARN != "arn:listener" || len(begun.AWS.DeployJournal.StepOrder) != 1 || begun.AWS.DeployJournal.Resources["listener"].ARN != "arn:listener" {
		t.Fatal("transition mutated a prior snapshot")
	}
}
