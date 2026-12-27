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

func TestServiceJournalTransitionsKeepPriorSnapshot(t *testing.T) {
	initial := &state.AWSDeployJournal{
		Operation: state.OperationRepair, Status: state.StatusFailed, Attempt: 2,
		Resources: map[string]state.AWSDeployResource{"asg": {ARN: "arn:asg"}},
	}
	begun := beginServiceJournal(initial, state.OperationRepair, types.StepAWSServiceDeployStart, "start")
	if begun.Attempt != 3 || begun.Resources["asg"].ARN != "arn:asg" {
		t.Fatalf("retry lost attempt or resource: %+v", begun)
	}
	progressed := applyServiceJournalEvent(begun, state.ServiceStatusDeploying, state.OperationRepair, deployment.StepEvent{
		StepKey: types.StepAWSServiceDeployStart, Status: state.StatusProgress,
	}, "progress")
	progressed.Resources["asg"] = state.AWSDeployResource{ARN: "changed"}
	if initial.Attempt != 2 || initial.Resources["asg"].ARN != "arn:asg" || begun.UpdatedAt != "start" || begun.Resources["asg"].ARN != "arn:asg" {
		t.Fatal("transition mutated a prior snapshot")
	}
	if progressed.UpdatedAt != "progress" || progressed.Steps[types.StepAWSServiceDeployStart].Status != state.StatusRunning {
		t.Fatalf("progress was not recorded: %+v", progressed)
	}
}
