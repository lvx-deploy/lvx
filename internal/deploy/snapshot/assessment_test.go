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

package snapshot

import (
	"testing"

	"lvx-deploy/internal/planner"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

func TestJournalAssessmentDoesNotInventLiveReadiness(t *testing.T) {
	j := &state.AWSDeployJournal{Operation: state.OperationCreate, Status: state.StatusRunning, CurrentStep: "done", Steps: map[string]state.Step{"done": {Status: state.StatusSuccess}}}
	if AssessJournal(j).Actionable {
		t.Fatal("completed current step should not request a resume")
	}
	j.Steps["failed"] = state.Step{Status: state.StatusFailed}
	if !AssessJournal(j).Actionable {
		t.Fatal("failed step lost from resume facts")
	}
	j.Status = state.StatusSuccess
	j.Steps = nil
	diff := &planner.DiffResult{Plan: &types.Project{}, State: &types.Project{Keys: []types.Key{{ID: "key-1", State: state.Key{Status: state.KeyStatusActive, AWS: &state.KeyAWS{SecretARN: "arn:key"}}}}}}
	op := planner.Operation{Action: common.ActionCreate, ComponentType: common.ComponentKindKey, ComponentID: "key-1"}
	if StepStatus(op, diff, j, types.StepAWSKeySecretEnsure, false) != state.StatusSuccess {
		t.Fatal("compact secret handle is not represented as saved evidence")
	}
	op.Action = common.ActionRotate
	if InfersCompletion(op, diff, j) {
		t.Fatal("fresh rotation inferred completion from an old successful snapshot")
	}
	if StepStatus(op, diff, j, types.StepAWSKeySecretEnsure, true) != state.StatusPending {
		t.Fatal("upcoming work treated as already complete")
	}
}
func TestImageAndEndpointFollowUpFacts(t *testing.T) {
	image := state.Image{Component: state.ComponentID("img-1"), Status: state.ImageStatusError}
	diff := &planner.DiffResult{Plan: &types.Project{Assets: types.ProjectAssets{Images: []plan.Image{{Component: plan.ComponentID("img-1")}}}}, State: &types.Project{Assets: types.ProjectAssets{StateImages: []state.Image{image}}}}
	if f := AssessImage(diff, image); !f.ShowBlock || f.Action != RetryImage {
		t.Fatalf("failed image facts=%+v", f)
	}
	diff.Images.ToBuild = []plan.Image{{Component: plan.ComponentID("img-1")}}
	if f := AssessImage(diff, image); f.ShowBlock || f.Action != RetryImage {
		t.Fatalf("scheduled retry should use its existing retry note: %+v", f)
	}
	diff.Plan.Assets.Images[0].OnDeploy = common.ActionDelete
	if CommonImageAction(diff) != NoImageAction || AssessImage(diff, image).ShowBlock {
		t.Fatal("planned image delete suggested a new build")
	}
	endpoint := types.Endpoint{State: state.Endpoint{Status: state.EndpointStatusWaiting}}
	if f := AssessEndpoint(endpoint); !f.Waiting || f.WaitingOn != state.EndpointWaitingOnDNSValidation {
		t.Fatalf("WAITING endpoint facts=%+v", f)
	}
	if StepDone(planner.Operation{}, "", nil, nil) {
		t.Fatal("empty snapshot invented completion")
	}
}
