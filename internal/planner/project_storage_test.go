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

package planner

import (
	"testing"

	"lvx-deploy/internal/types"
	plantypes "lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

func TestCompareProjectStorage_UnbootstrappedProjectNeedsBucket(t *testing.T) {
	planProject := projectStorageTestPlan()
	stateProject := &types.Project{ID: planProject.ID}

	if diff := compareProjectStorage(planProject, stateProject); !diff.NeedsBucket {
		t.Fatal("expected unbootstrapped project plan to include project storage")
	}
}

func TestCompareProjectStorage_BootstrappedMissingBucketNeedsRecovery(t *testing.T) {
	planProject := projectStorageTestPlan()
	stateProject := &types.Project{
		ID: planProject.ID,
		StateProvider: state.ProjectProvider{AWS: &state.ProviderAWS{
			Region:             "us-west-2",
			AccountID:          "123456789012",
			BootstrapStackName: "lvx-prj-test1234-bootstrap",
			AutomationRoleARN:  "arn:aws:iam::123456789012:role/LvxDeployAutomationRole-prj-test1234",
		}},
	}

	if diff := compareProjectStorage(planProject, stateProject); !diff.NeedsBucket {
		t.Fatal("expected a bootstrapped project with a missing bucket to schedule recovery")
	}
}

func TestBuildExecutionPlan_RetainedProjectShellDeleteIsSettled(t *testing.T) {
	planProject := projectStorageTestPlan()
	stateProject := &types.Project{
		ID: planProject.ID,
		StateProvider: state.ProjectProvider{AWS: &state.ProviderAWS{
			Region:    "us-west-2",
			AccountID: "123456789012",
		}},
	}

	executionPlan, err := BuildExecutionPlan(
		planProject,
		stateProject,
		ExecutionPlanOptions{Mode: PlanModeLocal},
	)
	if err != nil {
		t.Fatal(err)
	}
	if executionPlan.NeedsProjectStorage() {
		t.Fatal("retained state after successful project-shell deletion must not recreate project storage")
	}
	if executionPlan.HasPendingWork() {
		t.Fatalf("expected retained post-delete plan to be settled, got operations: %+v", executionPlan.Operations)
	}
}

func projectStorageTestPlan() *types.Project {
	return &types.Project{
		ID: "prj-test1234",
		Provider: plantypes.Provider{AWS: &plantypes.ProviderAWS{
			Region: "us-west-2",
		}},
	}
}
