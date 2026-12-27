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
	"strings"
	"testing"

	"lvx-deploy/internal/clioutput/styles"
	"lvx-deploy/internal/deploypolicy"
	"lvx-deploy/internal/planner"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
	plantypes "lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

func TestPendingOperationCount_IncludesProjectShellDelete(t *testing.T) {
	f := &Formatter{
		diff: &planner.DiffResult{
			Project: planner.ProjectDiff{ToDestroyShell: true},
		},
	}
	if f.pendingOperationCount() != 1 {
		t.Fatalf("pendingOperationCount = %d, want 1", f.pendingOperationCount())
	}
}

func TestPendingOperationCount_IncludesDeferredProjectShellDelete(t *testing.T) {
	f := &Formatter{
		diff: &planner.DiffResult{
			Project: planner.ProjectDiff{DeletePending: true, ToDestroyShell: false},
		},
		operations: []planner.Operation{{
			Number: 1, Total: 1,
			Action: common.ActionDelete, ComponentType: common.ComponentKindCredentials,
		}},
	}
	if f.pendingOperationCount() != 2 {
		t.Fatalf("pendingOperationCount = %d, want 2", f.pendingOperationCount())
	}
}

func TestFormatOrderOfOperations_ProjectDeleteDeferredWithLiveModel(t *testing.T) {
	planProj := &types.Project{
		ID:       "prj-test1234",
		Name:     "demo",
		OnDeploy: common.ActionDelete,
		Assets: types.ProjectAssets{
			Models: []plantypes.Model{{
				Component: plantypes.Component{ID: "mdl-test1234", Name: "alpha"},
			}},
		},
	}
	stateProj := &types.Project{
		ID: "prj-test1234",
		Assets: types.ProjectAssets{
			StateModels: []state.Model{{
				Component: state.ComponentID("mdl-test1234"),
				Status:    state.ModelStatusReady,
			}},
		},
	}
	execPlan, err := planner.BuildExecutionPlan(planProj, stateProj, planner.ExecutionPlanOptions{Mode: planner.PlanModeLocal})
	if err != nil {
		t.Fatal(err)
	}
	if execPlan.Diff.Project.ToDestroyShell {
		t.Fatal("expected shell delete to wait on live model")
	}
	f := NewFormatterFromExecutionPlan(execPlan, "lvx-plan.yaml", "lvx-state.yaml", false).
		WithStyles(styles.New(false))
	got := f.formatOrderOfOperations()
	if !strings.Contains(got, "after remaining components") {
		t.Fatalf("expected deferred project delete hint, got:\n%s", got)
	}
	if !strings.Contains(got, "1/1 Delete project bucket, workers, and IAM") {
		t.Fatalf("expected deferred project delete line, got:\n%s", got)
	}
	for _, op := range execPlan.Operations {
		if op.ComponentType == common.ComponentKindProject {
			t.Fatal("project shell delete should not be in execution ops while components remain")
		}
	}
}

func TestFormatOrderOfOperations_ProjectShellDelete(t *testing.T) {
	execPlan, err := planner.BuildExecutionPlan(
		&types.Project{ID: "prj-test1234", OnDeploy: common.ActionDelete},
		&types.Project{ID: "prj-test1234", StateProvider: state.ProjectProvider{
			AWS: &state.ProviderAWS{Storage: state.Storage{BucketName: "bucket"}},
		}},
		planner.ExecutionPlanOptions{Mode: planner.PlanModeLocal},
	)
	if err != nil {
		t.Fatal(err)
	}
	f := NewFormatterFromExecutionPlan(execPlan, "lvx-plan.yaml", "lvx-state.yaml", true)
	got := f.formatOrderOfOperations()
	if !strings.Contains(got, "1/1 Delete project bucket, workers, and IAM\n") {
		t.Fatalf("expected project shell delete op, got:\n%s", got)
	}
	if !strings.Contains(got, "Delete staging CloudWatch log groups") {
		t.Fatalf("expected logs substep, got:\n%s", got)
	}
}

func TestFormatOrderOfOperations_ProjectCascadeUsesExecutableShellOperation(t *testing.T) {
	planProj := &types.Project{
		ID:       "prj-test1234",
		OnDeploy: common.ActionDelete,
		Network: &types.Network{Plan: types.NetworkConfig{
			Foundation: types.NetworkFoundationConfig{OnDeploy: common.ActionDelete, Enabled: true},
			Edge:       types.NetworkEdgeConfig{OnDeploy: common.ActionDelete, Enabled: true},
		}},
	}
	stateProj := &types.Project{
		ID: "prj-test1234",
		Network: &types.Network{State: types.NetworkState{
			Status: state.NetworkStatusReady,
			AWS: &types.NetworkStateAWS{Foundation: types.NetworkStateAWSFoundation{
				Readiness: types.NetworkStateAWSFoundationReadiness{PublicRouting: state.PublicRoutingReady},
			}},
		}},
	}
	execPlan, err := planner.BuildExecutionPlan(planProj, stateProj, planner.ExecutionPlanOptions{Mode: planner.PlanModeLocal})
	if err != nil {
		t.Fatal(err)
	}
	got := NewFormatterFromExecutionPlan(execPlan, "lvx-plan.yaml", "lvx-state.yaml", false).
		WithStyles(styles.New(false)).formatOrderOfOperations()
	if !strings.Contains(got, "2/2 Delete project bucket, workers, and IAM") {
		t.Fatalf("expected executable project shell operation last, got:\n%s", got)
	}
	if strings.Contains(got, "after remaining components") {
		t.Fatalf("cascade shell operation must not be display-only:\n%s", got)
	}
}

func TestDeployBlockerError_ProjectDeleteInFlightWorkerAndService(t *testing.T) {
	service := types.Service{
		ID:       "srv-test1234",
		OnDeploy: common.ActionDelete,
		Plan:     types.ServiceConfig{Name: "api"},
		State:    types.ServiceState{Status: state.ServiceStatusDeploying},
	}
	planProj := &types.Project{
		ID:       "prj-test1234",
		OnDeploy: common.ActionDelete,
		Services: []types.Service{service},
	}
	stateProj := &types.Project{
		ID:       "prj-test1234",
		Services: []types.Service{service},
		StateProvider: state.ProjectProvider{AWS: &state.ProviderAWS{
			TempEC2Workers: state.StagingWorkers{ModelStaging: common.StagingQueue{
				Worker: &common.StagingWorkerSnapshot{
					InstanceID: "i-worker",
					Status:     common.StagingWorkerStatusRunning,
				},
			}},
		}},
	}
	execPlan, err := planner.BuildExecutionPlan(planProj, stateProj, planner.ExecutionPlanOptions{Mode: planner.PlanModeLocal})
	if err != nil {
		t.Fatal(err)
	}
	f := NewFormatterFromExecutionPlan(execPlan, "lvx-plan.yaml", "lvx-state.yaml", false)
	err = DeployBlockerError(deploypolicy.Assess(f.diff, f.quotaShortfalls))
	if err == nil {
		t.Fatal("expected active worker/service to block project deletion")
	}
	for _, want := range []string{
		"model staging or image build workers are still running",
		"service api is still starting",
	} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("blocker error missing %q: %v", want, err)
		}
	}
}

func TestDeployBlockerError_ProjectDeleteInFlight(t *testing.T) {
	f := &Formatter{
		diff: &planner.DiffResult{
			Project: planner.ProjectDiff{DeletePending: true},
			Plan: &types.Project{
				Services: []types.Service{{
					ID:    "srv-test1234",
					Plan:  types.ServiceConfig{Name: "api"},
					State: types.ServiceState{Status: state.ServiceStatusDeploying},
				}},
			},
			State: &types.Project{ID: "prj-test1234"},
		},
	}
	if err := DeployBlockerError(deploypolicy.Assess(f.diff, f.quotaShortfalls)); err == nil {
		t.Fatal("expected deploy blocker for in-flight service")
	}
}
