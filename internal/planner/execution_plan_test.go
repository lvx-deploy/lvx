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
	"context"
	"testing"

	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/state"
)

func TestBuildExecutionPlan_LocalRepairWhenReadinessDegraded(t *testing.T) {
	planNet := testPlanNetwork(true)
	stateNet := testStateNetwork(state.NetworkStatusFoundationReady)
	stateNet.State.AWS.Foundation.Readiness.PublicRouting = state.PublicRoutingDegraded

	project := &types.Project{
		ID:      "prj-test",
		Network: planNet,
	}
	stateProject := &types.Project{
		ID:      "prj-test",
		Network: stateNet,
	}

	execPlan, err := BuildExecutionPlan(project, stateProject, ExecutionPlanOptions{Mode: PlanModeLocal})
	if err != nil {
		t.Fatal(err)
	}
	if execPlan.Diff.Network.ToRepairFoundation == nil {
		t.Fatal("expected ToRepairFoundation when public routing is degraded")
	}
	if execPlan.Diff.Network.ToCreateFoundation != nil {
		t.Fatal("expected no ToCreateFoundation for repair case")
	}
}

func TestBuildExecutionPlan_LocalNoNetworkWhenReady(t *testing.T) {
	project := &types.Project{ID: "prj-test", Network: testPlanNetwork(false)}
	stateProject := &types.Project{ID: "prj-test", Network: testStateNetwork(state.NetworkStatusFoundationReady)}

	execPlan, err := BuildExecutionPlan(project, stateProject, ExecutionPlanOptions{Mode: PlanModeLocal})
	if err != nil {
		t.Fatal(err)
	}
	if execPlan.Diff.Network.Count() != 0 {
		t.Fatalf("expected no network ops, got %+v", execPlan.Diff.Network)
	}
	if len(execPlan.Operations) != 0 || execPlan.Diff.OperationCount() != 0 {
		t.Fatalf("expected no operations when prerequisites are ready and no work is planned: %+v", execPlan)
	}
}

func TestBuildExecutionPlan_DeployAuditAddsRepair(t *testing.T) {
	project := &types.Project{ID: "prj-test", Network: testPlanNetwork(true)}
	stateProject := &types.Project{ID: "prj-test", Network: testStateNetwork(state.NetworkStatusFoundationReady)}

	execPlan, err := BuildExecutionPlan(project, stateProject, ExecutionPlanOptions{
		Mode: PlanModeDeploy,
		NetworkFoundationAudit: func(context.Context) (*NetworkFoundationAuditResult, error) {
			return &NetworkFoundationAuditResult{RepairNeeded: true, PublicRoutingReady: false}, nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if execPlan.Diff.Network.ToRepairFoundation == nil {
		t.Fatal("expected repair op from deploy audit")
	}
	if !execPlan.AWSEnriched {
		t.Fatal("expected AWSEnriched")
	}
}

func TestBuildExecutionPlan_DeployAuditClearsStaleRepair(t *testing.T) {
	planNet := testPlanNetwork(true)
	stateNet := testStateNetwork(state.NetworkStatusFoundationReady)
	stateNet.State.AWS.Foundation.Readiness.PublicRouting = state.PublicRoutingDegraded

	project := &types.Project{ID: "prj-test", Network: planNet}
	stateProject := &types.Project{ID: "prj-test", Network: stateNet}

	execPlan, err := BuildExecutionPlan(project, stateProject, ExecutionPlanOptions{
		Mode: PlanModeDeploy,
		NetworkFoundationAudit: func(context.Context) (*NetworkFoundationAuditResult, error) {
			return &NetworkFoundationAuditResult{RepairNeeded: false, PublicRoutingReady: true}, nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if execPlan.Diff.Network.ToRepairFoundation != nil {
		t.Fatal("expected no repair when audit reports ready")
	}
	if stateProject.Network.State.AWS.Foundation.Readiness.PublicRouting != state.PublicRoutingReady {
		t.Fatal("expected readiness updated on state project")
	}
}

func TestExecutionPlan_HasNetworkFoundationWork(t *testing.T) {
	execPlan := &ExecutionPlan{
		Operations: []Operation{{
			ComponentType: common.ComponentKindNetwork,
			ComponentID:   NetworkFoundationRepairComponentID,
			Action:        common.ActionRepair,
		}},
	}
	if !execPlan.HasNetworkFoundationWork() {
		t.Fatal("expected foundation work")
	}
}

func TestExecutionPlan_HasNetworkFoundationWorkExcludesDelete(t *testing.T) {
	execPlan := &ExecutionPlan{
		Diff: &DiffResult{Network: NetworkDiff{ToDestroy: &types.Network{}}},
		Operations: []Operation{{
			ComponentType: common.ComponentKindNetwork,
			ComponentID:   NetworkFoundationComponentID,
			Action:        common.ActionDelete,
		}},
	}
	if execPlan.HasNetworkFoundationWork() {
		t.Fatal("expected foundation delete to be excluded from early foundation work")
	}
	if !execPlan.HasNetworkDestroy() {
		t.Fatal("expected full network delete to be detected separately")
	}
}

func TestBuildExecutionPlan_InitialNetworkCreatesFoundationBeforeEdge(t *testing.T) {
	planNetwork := testPlanNetwork(true)
	planNetwork.Plan.Foundation.OnDeploy = common.ActionCreate
	project := &types.Project{ID: "prj-test", Network: planNetwork}

	execPlan, err := BuildExecutionPlan(project, &types.Project{ID: "prj-test"}, ExecutionPlanOptions{Mode: PlanModeLocal})
	if err != nil {
		t.Fatal(err)
	}
	if len(execPlan.Operations) != 2 {
		t.Fatalf("operations = %d, want foundation and edge", len(execPlan.Operations))
	}
	if execPlan.Operations[0].ComponentID != NetworkFoundationComponentID {
		t.Fatalf("operation 1 = %+v, want foundation", execPlan.Operations[0])
	}
	if execPlan.Operations[1].ComponentID != NetworkEdgeComponentID {
		t.Fatalf("operation 2 = %+v, want edge", execPlan.Operations[1])
	}
	if !execPlan.HasNetworkFoundationWork() || !execPlan.HasNetworkEdgeCreate() {
		t.Fatalf("execution plan helpers do not expose both phases: %+v", execPlan.Diff.Network)
	}
}
