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
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

func testPlanNetwork(ingressEnabled bool) *types.Network {
	return &types.Network{
		Plan: types.NetworkConfig{
			Foundation: types.NetworkFoundationConfig{
				Enabled:   true,
				CIDR:      plan.DefaultNetworkCIDR,
				ZoneCount: plan.DefaultNetworkZoneCount,
			},
			Edge: types.NetworkEdgeConfig{Enabled: ingressEnabled},
		},
	}
}

func testStateNetwork(status state.NetworkStatus) *types.Network {
	n := &types.Network{State: types.NetworkState{Status: status}}
	if status == state.NetworkStatusFoundationReady || status == state.NetworkStatusReady {
		n.State.AWS = &types.NetworkStateAWS{
			Foundation: types.NetworkStateAWSFoundation{
				Readiness: types.NetworkStateAWSFoundationReadiness{
					PublicRouting: state.PublicRoutingReady,
				},
				VPC:     types.NetworkStateAWSVPC{ID: "vpc-test", Status: state.ResourceNodeStatusReady},
				IGW:     types.NetworkStateAWSIGW{ID: "igw-test", Status: state.ResourceNodeStatusReady},
				AZCount: plan.DefaultNetworkZoneCount,
				Subnets: []types.NetworkStateAWSSubnet{
					{ID: "subnet-1", Public: true, Status: state.ResourceNodeStatusReady},
					{ID: "subnet-2", Public: true, Status: state.ResourceNodeStatusReady},
				},
				RouteTables: []types.NetworkStateAWSRouteTable{
					{ID: "rtb-1", Public: true, Status: state.ResourceNodeStatusReady},
				},
			},
		}
	}
	return n
}

func TestCompareNetwork_EdgeEnabledReadyNoOp(t *testing.T) {
	diff := compareNetwork(testPlanNetwork(true), testStateNetwork(state.NetworkStatusReady))
	if diff.ToCreateEdge != nil || diff.ToDeleteEdge != nil || diff.ToCreateFoundation != nil {
		t.Fatalf("expected no network ops, got %+v", diff)
	}
}

func TestCompareNetwork_EdgeDisabledReadyNoDeleteWithoutIntent(t *testing.T) {
	plan := testPlanNetwork(false)
	diff := compareNetwork(plan, testStateNetwork(state.NetworkStatusReady))
	if diff.ToDeleteEdge != nil {
		t.Fatal("expected no ToDeleteEdge without edge.on_deploy DELETE")
	}
}

func TestCompareNetwork_EdgeDisabledReadyDeletesEdgeWithIntent(t *testing.T) {
	plan := testPlanNetwork(false)
	plan.Plan.Edge.OnDeploy = common.ActionDelete
	diff := compareNetwork(plan, testStateNetwork(state.NetworkStatusReady))
	if diff.ToDeleteEdge == nil {
		t.Fatal("expected ToDeleteEdge")
	}
}

func TestCompareNetwork_EdgeEnabledFoundationReadyCreatesEdge(t *testing.T) {
	diff := compareNetwork(testPlanNetwork(true), testStateNetwork(state.NetworkStatusFoundationReady))
	if diff.ToCreateEdge == nil {
		t.Fatal("expected ToCreateEdge")
	}
	if diff.ToDeleteEdge != nil {
		t.Fatal("expected no ToDeleteEdge")
	}
}

func TestCompareNetwork_EdgeDisabledFoundationReadyNoEdgeOp(t *testing.T) {
	diff := compareNetwork(testPlanNetwork(false), testStateNetwork(state.NetworkStatusFoundationReady))
	if diff.ToCreateEdge != nil || diff.ToDeleteEdge != nil {
		t.Fatalf("expected no edge ops, got %+v", diff)
	}
}

func TestCompareNetwork_InitialCreateEdgeDisabledSkipsEdgeCreate(t *testing.T) {
	plan := testPlanNetwork(false)
	plan.Plan.Foundation.OnDeploy = common.ActionCreate
	diff := compareNetwork(plan, testStateNetwork(""))
	if diff.ToCreateFoundation == nil {
		t.Fatal("expected ToCreateFoundation")
	}
	if diff.ToCreateEdge != nil {
		t.Fatal("expected no ToCreateEdge when edge is disabled")
	}
}

func TestCompareNetwork_InitialCreateEdgeEnabledCreatesFoundationAndEdge(t *testing.T) {
	plan := testPlanNetwork(true)
	plan.Plan.Foundation.OnDeploy = common.ActionCreate
	diff := compareNetwork(plan, nil)
	if diff.ToCreateFoundation == nil {
		t.Fatal("expected ToCreateFoundation")
	}
	if diff.ToCreateEdge == nil {
		t.Fatal("expected ToCreateEdge in the same plan")
	}
}

func TestCompareNetwork_EdgeUpdateOnReadyCreatesEdgeWork(t *testing.T) {
	plan := testPlanNetwork(true)
	plan.Plan.Edge.OnDeploy = common.ActionUpdate
	diff := compareNetwork(plan, testStateNetwork(state.NetworkStatusReady))
	if diff.ToCreateEdge == nil {
		t.Fatal("expected ToCreateEdge for edge UPDATE on READY network")
	}
}

func TestCompareNetwork_FoundationZoneExpansionRepair(t *testing.T) {
	planNet := testPlanNetwork(false)
	planNet.Plan.Foundation.ZoneCount = 3
	stateNet := testStateNetwork(state.NetworkStatusFoundationReady)
	diff := compareNetwork(planNet, stateNet)
	if diff.ToRepairFoundation == nil {
		t.Fatal("expected ToRepairFoundation when plan zone_count exceeds deployed AZs")
	}
}

func TestBuildOperations_FoundationZoneExpansionLabelAndSkipsNetworkUpdate(t *testing.T) {
	planProj := &types.Project{
		ID:      "prj-test",
		Network: testPlanNetwork(false),
	}
	planProj.Network.Plan.Foundation.OnDeploy = common.ActionUpdate
	planProj.Network.Plan.Foundation.ZoneCount = 3

	stateProj := &types.Project{
		ID:      "prj-test",
		Network: testStateNetwork(state.NetworkStatusFoundationReady),
	}

	p := NewPlanner(planProj, stateProj)
	ops := p.BuildOperations()
	var repairName string
	var hasNetworkUpdate bool
	for _, op := range ops {
		if op.ComponentID == NetworkFoundationRepairComponentID {
			repairName = op.ComponentName
		}
		if op.ComponentType == common.ComponentKindNetwork && op.Action == common.ActionUpdate {
			hasNetworkUpdate = true
		}
	}
	if repairName != "foundation (expand to 3 zones)" {
		t.Fatalf("repair name = %q, want foundation (expand to 3 zones)", repairName)
	}
	if hasNetworkUpdate {
		t.Fatal("expected redundant Update Network op to be omitted during zone expansion")
	}
}

func TestBuildOperations_NetworkEdgeDeleteBeforeStagingWhenRecreating(t *testing.T) {
	plan := testPlanNetwork(false)
	plan.Plan.Edge.OnDeploy = common.ActionDelete
	p := &Planner{diff: &DiffResult{
		Network: NetworkDiff{
			ToDeleteEdge: plan,
			ToCreateEdge: testPlanNetwork(true),
		},
	}}
	ops := p.buildOperationOrder()
	if len(ops) == 0 {
		t.Fatal("expected operations")
	}
	first := ops[0]
	if first.ComponentID != "network-edge" || first.Action != common.ActionDelete {
		t.Fatalf("expected first op network edge delete before recreate, got %+v", first)
	}
}

func TestBuildOperations_AssetDeletesBeforeNetworkEdge(t *testing.T) {
	planNet := testPlanNetwork(false)
	planNet.Plan.Edge.OnDeploy = common.ActionDelete
	srv := types.Service{ID: "srv-1", OnDeploy: common.ActionDelete, Plan: types.ServiceConfig{Name: "api"}}
	mdl := plan.Model{Component: plan.Component{ID: "mdl-1", OnDeploy: common.ActionDelete, Name: "model-a"}}
	img := plan.Image{Component: plan.Component{ID: "img-1", OnDeploy: common.ActionDelete, Name: "bundle-a"}}
	p := &Planner{diff: &DiffResult{
		Network:  NetworkDiff{ToDeleteEdge: planNet},
		Services: ServiceDiff{ToDestroy: []types.Service{srv}},
		Models:   ModelDiff{ToDestroy: []plan.Model{mdl}},
		Images:   ImageDiff{ToDestroy: []plan.Image{img}},
	}}
	ops := p.buildOperationOrder()
	if len(ops) != 4 {
		t.Fatalf("ops=%d, want service/model/image/edge deletes", len(ops))
	}
	if ops[0].ComponentType != common.ComponentKindService {
		t.Fatalf("op[0]=%+v, want service delete first", ops[0])
	}
	if ops[1].ComponentType != common.ComponentKindModel {
		t.Fatalf("op[1]=%+v, want model delete before network edge", ops[1])
	}
	if ops[2].ComponentType != common.ComponentKindImage {
		t.Fatalf("op[2]=%+v, want image delete before network edge", ops[2])
	}
	if ops[3].ComponentID != "network-edge" {
		t.Fatalf("op[3]=%+v, want network edge delete last", ops[3])
	}
}

func TestBuildOperations_NetworkEdgeDeleteAfterEndpointAndService(t *testing.T) {
	plan := testPlanNetwork(false)
	plan.Plan.Edge.OnDeploy = common.ActionDelete
	srv := types.Service{ID: "srv-1", OnDeploy: common.ActionDelete, Plan: types.ServiceConfig{Name: "api"}}
	ept := types.Endpoint{ID: "ept-1", OnDeploy: common.ActionDelete, Plan: types.EndpointConfig{Name: "ep", ServiceID: "srv-1"}}
	p := &Planner{diff: &DiffResult{
		Network:   NetworkDiff{ToDeleteEdge: plan},
		Services:  ServiceDiff{ToDestroy: []types.Service{srv}},
		Endpoints: EndpointDiff{ToDestroy: []types.Endpoint{ept}},
	}}
	ops := p.buildOperationOrder()
	if len(ops) != 3 {
		t.Fatalf("ops=%d, want endpoint/service/edge delete", len(ops))
	}
	if ops[0].ComponentType != common.ComponentKindEndpoint || ops[0].Action != common.ActionDelete {
		t.Fatalf("op[0]=%+v, want endpoint delete first", ops[0])
	}
	if ops[1].ComponentType != common.ComponentKindService || ops[1].Action != common.ActionDelete {
		t.Fatalf("op[1]=%+v, want service delete second", ops[1])
	}
	if ops[2].ComponentID != "network-edge" || ops[2].Action != common.ActionDelete {
		t.Fatalf("op[2]=%+v, want network edge delete last", ops[2])
	}
}
