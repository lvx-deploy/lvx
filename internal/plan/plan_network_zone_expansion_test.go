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
	"lvx-deploy/internal/deploy/snapshot"
	"lvx-deploy/internal/planner"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/state"
)

func TestPlanSteps_FoundationZoneExpansionPendingOnly(t *testing.T) {
	planNet := &types.Network{
		Plan: types.NetworkConfig{
			Foundation: types.NetworkFoundationConfig{
				Enabled:   true,
				ZoneCount: 3,
			},
		},
	}
	stateNet := &types.Network{
		State: types.NetworkState{
			Status: types.NetworkStatusFoundationReady,
			AWS: &types.NetworkStateAWS{
				Foundation: types.NetworkStateAWSFoundation{
					Readiness: types.NetworkStateAWSFoundationReadiness{
						PublicRouting: state.PublicRoutingReady,
					},
					VPC:     types.NetworkStateAWSVPC{ID: "vpc-1"},
					IGW:     types.NetworkStateAWSIGW{ID: "igw-1"},
					AZCount: 2,
					Subnets: []types.NetworkStateAWSSubnet{
						{ID: "subnet-1", Public: true},
						{ID: "subnet-2", Public: true},
					},
					RouteTables: []types.NetworkStateAWSRouteTable{
						{ID: "rtb-1", Public: true},
					},
				},
			},
		},
	}
	diff := &planner.DiffResult{
		Plan:  &types.Project{ID: "prj-test", Network: planNet},
		State: &types.Project{ID: "prj-test", Network: stateNet},
	}
	op := planner.Operation{
		Action:        common.ActionRepair,
		ComponentType: common.ComponentKindNetwork,
		ComponentID:   planner.NetworkFoundationRepairComponentID,
		ComponentName: "foundation (expand to 3 zones)",
		Component:     planNet,
	}
	steps := PlanStepsForOperation(op, PlanStepsOptions{Diff: diff, Verbose: true})
	if len(steps) == 0 {
		t.Fatal("expected pending foundation steps for zone expansion")
	}
	keys := make([]string, len(steps))
	for i, s := range steps {
		keys[i] = s.Key
	}
	for _, want := range []string{
		types.StepAWSCreateSubnetsPublic,
		types.StepAWSAttachIGWRoutesPublic,
		types.StepAWSAssociateRoutesPublic,
	} {
		if !containsString(keys, want) {
			t.Fatalf("expected pending step %q, got keys %v", want, keys)
		}
	}
	for _, absent := range []string{types.StepAWSCreateVPC, types.StepAWSCreateIGW, types.StepAWSCreateRouteTablesPublic} {
		if containsString(keys, absent) {
			t.Fatalf("expected %q filtered out, got keys %v", absent, keys)
		}
	}
}

func TestRenderOperation_FoundationZoneExpansionLabelAndVerb(t *testing.T) {
	planNet := &types.Network{
		Plan: types.NetworkConfig{
			Foundation: types.NetworkFoundationConfig{Enabled: true, ZoneCount: 3},
		},
	}
	stateNet := &types.Network{
		State: types.NetworkState{
			Status: types.NetworkStatusFoundationReady,
			AWS: &types.NetworkStateAWS{
				Foundation: types.NetworkStateAWSFoundation{
					Readiness: types.NetworkStateAWSFoundationReadiness{
						PublicRouting: state.PublicRoutingReady,
					},
					VPC:     types.NetworkStateAWSVPC{ID: "vpc-1"},
					IGW:     types.NetworkStateAWSIGW{ID: "igw-1"},
					AZCount: 2,
					Subnets: []types.NetworkStateAWSSubnet{
						{ID: "subnet-1", Public: true},
						{ID: "subnet-2", Public: true},
					},
				},
			},
		},
	}
	diff := &planner.DiffResult{
		Plan:  &types.Project{ID: "prj-test", Network: planNet},
		State: &types.Project{ID: "prj-test", Network: stateNet},
	}
	f := &Formatter{
		diff: diff,
		operations: []planner.Operation{{
			Number:        1,
			Total:         1,
			Action:        common.ActionRepair,
			ComponentType: common.ComponentKindNetwork,
			ComponentID:   planner.NetworkFoundationRepairComponentID,
			ComponentName: "foundation (expand to 3 zones)",
			Component:     planNet,
		}},
		verbose: true,
		sty:     styles.New(false),
	}
	got := f.formatOrderOfOperations()
	if !strings.Contains(got, "1/1 Expand network foundation to 3 zones\n") {
		t.Fatalf("expected Expand + zone count label, got:\n%s", got)
	}
	if strings.Contains(got, "Repair network") {
		t.Fatalf("expected Repair verb hidden for zone expansion, got:\n%s", got)
	}
}

func TestStepCheckbox_FoundationZoneExpansionIGWFromState(t *testing.T) {
	planNet := &types.Network{
		Plan: types.NetworkConfig{
			Foundation: types.NetworkFoundationConfig{Enabled: true, ZoneCount: 3},
		},
	}
	stateNet := &types.Network{
		State: types.NetworkState{
			Status: types.NetworkStatusFoundationReady,
			AWS: &types.NetworkStateAWS{
				Foundation: types.NetworkStateAWSFoundation{
					VPC: types.NetworkStateAWSVPC{ID: "vpc-1"},
					IGW: types.NetworkStateAWSIGW{ID: "igw-1"},
					Subnets: []types.NetworkStateAWSSubnet{
						{ID: "subnet-1", Public: true},
						{ID: "subnet-2", Public: true},
					},
				},
			},
		},
	}
	diff := &planner.DiffResult{
		Plan:  &types.Project{ID: "prj-test", Network: planNet},
		State: &types.Project{ID: "prj-test", Network: stateNet},
	}
	f := &Formatter{diff: diff, sty: styles.New(false)}
	op := planner.Operation{
		Action:        common.ActionRepair,
		ComponentType: common.ComponentKindNetwork,
		ComponentID:   planner.NetworkFoundationRepairComponentID,
		Component:     planNet,
	}
	if got := f.stepCheckbox(op, nil, types.StepAWSCreateIGW); got != "[✓]" {
		t.Fatalf("IGW checkbox = %q, want success from state", got)
	}
	if got := f.stepCheckbox(op, nil, types.StepAWSCreateSubnetsPublic); got != "•" {
		t.Fatalf("public subnets checkbox = %q, want pending (2/3)", got)
	}
}

func containsString(haystack []string, needle string) bool {
	for _, s := range haystack {
		if s == needle {
			return true
		}
	}
	return false
}

func TestNetworkStepDone_PublicSubnetCountUsesPlanZoneCount(t *testing.T) {
	planNet := &types.Network{
		Plan: types.NetworkConfig{
			Foundation: types.NetworkFoundationConfig{ZoneCount: 3},
		},
	}
	stateNet := &types.Network{
		State: types.NetworkState{
			AWS: &types.NetworkStateAWS{
				Foundation: types.NetworkStateAWSFoundation{
					Subnets: []types.NetworkStateAWSSubnet{
						{ID: "subnet-1", Public: true},
						{ID: "subnet-2", Public: true},
					},
				},
			},
		},
	}
	if snapshot.NetworkStepDone(types.StepAWSCreateSubnetsPublic, planNet, stateNet) {
		t.Fatal("expected public subnets step pending when count < plan zone_count")
	}
}
