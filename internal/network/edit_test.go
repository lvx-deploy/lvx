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

package network

import (
	"testing"

	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

func TestEdit_ZoneCountExpandWhenDeployed(t *testing.T) {
	three := 3
	planProj := plan.Project{
		Network: plan.DefaultNetwork(plan.DefaultNetworkCIDR, 2),
	}
	stateProj := state.Project{
		Network: state.Network{
			Status: state.NetworkStatusFoundationReady,
			AWS: &state.NetworkAWS{
				Foundation: state.NetworkAWSFoundation{
					AZCount: 2,
				},
			},
		},
	}

	out, result := Edit(planProj, stateProj, EditRequest{ZoneCount: &three})
	if result.BlockReason != EditOK {
		t.Fatalf("BlockReason = %v, want OK", result.BlockReason)
	}
	if !result.Changed {
		t.Fatal("expected changed")
	}
	if out.Network.Foundation.ZoneCount != 3 {
		t.Fatalf("zone_count = %d, want 3", out.Network.Foundation.ZoneCount)
	}
	if out.Network.Foundation.OnDeploy != common.ActionUpdate {
		t.Fatalf("foundation on_deploy = %q, want UPDATE", out.Network.Foundation.OnDeploy)
	}
}

func TestEdit_ZoneCountDecreaseBlocked(t *testing.T) {
	one := 1
	planProj := plan.Project{
		Network: plan.DefaultNetwork(plan.DefaultNetworkCIDR, 2),
	}
	stateProj := state.Project{
		Network: state.Network{
			Status: state.NetworkStatusFoundationReady,
			AWS: &state.NetworkAWS{
				Foundation: state.NetworkAWSFoundation{AZCount: 2},
			},
		},
	}

	_, result := Edit(planProj, stateProj, EditRequest{ZoneCount: &one})
	if result.BlockReason != EditZoneCountDecrease {
		t.Fatalf("BlockReason = %v, want EditZoneCountDecrease", result.BlockReason)
	}
}

func TestEdit_CIDRImmutableWhenDeployed(t *testing.T) {
	cidr := "10.88.0.0/16"
	planProj := plan.Project{
		Network: plan.DefaultNetwork(plan.DefaultNetworkCIDR, 2),
	}
	stateProj := state.Project{
		Network: state.Network{Status: state.NetworkStatusFoundationReady},
	}

	_, result := Edit(planProj, stateProj, EditRequest{CIDR: &cidr})
	if result.BlockReason != EditImmutableCIDR {
		t.Fatalf("BlockReason = %v, want EditImmutableCIDR", result.BlockReason)
	}
}

func TestEdit_ZoneCountExpandSetsEdgeUpdateWhenEdgeDeployed(t *testing.T) {
	three := 3
	enabled := true
	planProj := plan.Project{
		Network: plan.Network{
			Foundation: plan.NetworkFoundation{
				Cidr:      plan.DefaultNetworkCIDR,
				ZoneCount: 2,
				Enabled:   &enabled,
			},
			Edge: plan.NetworkEdge{Enabled: true},
		},
	}
	stateProj := state.Project{
		Network: state.Network{
			Status: state.NetworkStatusReady,
			AWS: &state.NetworkAWS{
				Foundation: state.NetworkAWSFoundation{AZCount: 2},
				Edge: state.NetworkAWSEdge{
					LoadBalancer: &state.NetworkLoadBalancer{ARN: "arn:alb"},
				},
			},
		},
	}

	out, result := Edit(planProj, stateProj, EditRequest{ZoneCount: &three})
	if result.BlockReason != EditOK || !result.Changed {
		t.Fatalf("unexpected result: %+v", result)
	}
	if out.Network.Edge.OnDeploy != common.ActionUpdate {
		t.Fatalf("edge on_deploy = %q, want UPDATE", out.Network.Edge.OnDeploy)
	}
	if !result.ZoneCountEdgeUpdate {
		t.Fatal("expected ZoneCountEdgeUpdate")
	}
}
