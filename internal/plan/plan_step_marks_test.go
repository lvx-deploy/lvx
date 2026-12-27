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

package plan

import (
	"testing"

	"lvx-deploy/internal/clioutput"
	"lvx-deploy/internal/deploy/snapshot"
	"lvx-deploy/internal/planner"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/state"
)

func TestPlanSubstepMarkKind_JournalSuccess(t *testing.T) {
	diff := &planner.DiffResult{
		Plan:  &types.Project{ID: "prj-test"},
		State: &types.Project{ID: "prj-test"},
	}
	op := planner.Operation{
		Action:        common.ActionCreate,
		ComponentType: common.ComponentKindService,
		ComponentID:   "srv-1",
	}
	j := &state.AWSDeployJournal{
		Steps: map[string]state.Step{
			types.StepAWSServiceCreateASG: {Status: state.StatusSuccess},
		},
	}
	if got := planSubstepMarkKind(op, diff, j, types.StepAWSServiceCreateASG, false); got != clioutput.CheckboxSuccess {
		t.Fatalf("mark=%v want success", got)
	}
}

func TestPlanInfersSubstepCompletion_PreviewVsResume(t *testing.T) {
	diff := &planner.DiffResult{}
	rotate := planner.Operation{Action: common.ActionRotate, ComponentType: common.ComponentKindKey}
	if snapshot.InfersCompletion(rotate, diff, nil) {
		t.Fatal("key rotate must not infer")
	}
	createJournal := &state.AWSDeployJournal{
		Operation: state.OperationCreate,
		Status:    state.StatusSuccess,
	}
	create := planner.Operation{Action: common.ActionCreate, ComponentType: common.ComponentKindKey, ComponentID: "k1"}
	if !snapshot.InfersCompletion(create, diff, createJournal) {
		t.Fatal("matching compact create journal should allow inference")
	}
}

func TestPlanSubstepMarkKind_PendingWorkOnlyIgnoresStaleSuccess(t *testing.T) {
	diff := &planner.DiffResult{
		Plan:  &types.Project{ID: "prj-test"},
		State: &types.Project{ID: "prj-test"},
	}
	op := planner.Operation{
		Action:        common.ActionUpdate,
		ComponentType: common.ComponentKindService,
		ComponentID:   "srv-1",
	}
	j := &state.AWSDeployJournal{
		Steps: map[string]state.Step{
			types.StepAWSServiceCreateASG: {Status: state.StatusSuccess},
		},
	}
	if got := planSubstepMarkKind(op, diff, j, types.StepAWSServiceCreateASG, true); got != clioutput.CheckboxPending {
		t.Fatalf("mark=%v want pending", got)
	}
}
