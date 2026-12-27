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

	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/state"
)

func TestNeedsNATTopologyReconcile_MissingPrivateSubnetsDoesNotDiscardExistingTopology(t *testing.T) {
	d := &Deployer{
		network: types.Network{
			Plan: types.NetworkConfig{
				Foundation: types.NetworkFoundationConfig{ZoneCount: 3},
				Edge:       types.NetworkEdgeConfig{Enabled: true},
			},
		},
		state: &NetworkDeploymentState{
			PrivateSubnetIds: []string{"subnet-priv-1", "subnet-priv-2"},
		},
	}
	if d.needsNATTopologyReconcile(nil) {
		t.Fatal("expected create steps to add missing private-subnet routing without discarding existing topology")
	}
}

func TestNeedsNATTopologyReconcile_EdgeUpdateKeepsMatchingTopology(t *testing.T) {
	d := &Deployer{
		network: types.Network{
			Plan: types.NetworkConfig{
				Foundation: types.NetworkFoundationConfig{ZoneCount: 2},
				Edge: types.NetworkEdgeConfig{
					OnDeploy: common.ActionUpdate,
					Enabled:  true,
					Egress: types.NetworkEdgeEgressConfig{
						NATMode: common.NATModeSingle,
					},
				},
			},
		},
		state: &NetworkDeploymentState{
			PrivateSubnetIds: []string{"subnet-priv-1", "subnet-priv-2"},
		},
	}
	result := &AuditResult{Observed: ObservedNetworkState{
		NATEIPs:            []state.AWSDeployResource{{ID: "eipalloc-1"}},
		NATGateways:        []state.AWSDeployResource{{ID: "nat-1"}},
		PrivateRouteTables: []state.AWSDeployResource{{ID: "rtb-1"}},
	}}

	if d.needsNATTopologyReconcile(result) {
		t.Fatal("expected an unrelated edge update to preserve matching NAT topology")
	}
}

func TestNeedsNATTopologyReconcile_EdgeUpdateCompletesMissingGatewayInPlace(t *testing.T) {
	d := &Deployer{
		network: types.Network{
			Plan: types.NetworkConfig{
				Foundation: types.NetworkFoundationConfig{ZoneCount: 2},
				Edge: types.NetworkEdgeConfig{
					OnDeploy: common.ActionUpdate,
					Enabled:  true,
					Egress: types.NetworkEdgeEgressConfig{
						NATMode: common.NATModeSingle,
					},
				},
			},
		},
		state: &NetworkDeploymentState{
			PrivateSubnetIds: []string{"subnet-priv-1", "subnet-priv-2"},
		},
	}
	result := &AuditResult{Observed: ObservedNetworkState{
		NATEIPs:            []state.AWSDeployResource{{ID: "eipalloc-1"}},
		PrivateRouteTables: []state.AWSDeployResource{{ID: "rtb-1"}},
	}}

	if d.needsNATTopologyReconcile(result) {
		t.Fatal("expected create steps to add the missing gateway without discarding existing topology")
	}
}

func TestNeedsNATTopologyReconcile_EdgeUpdateRebuildsSurplusTopology(t *testing.T) {
	d := &Deployer{
		network: types.Network{
			Plan: types.NetworkConfig{
				Foundation: types.NetworkFoundationConfig{ZoneCount: 2},
				Edge: types.NetworkEdgeConfig{
					OnDeploy: common.ActionUpdate,
					Enabled:  true,
					Egress: types.NetworkEdgeEgressConfig{
						NATMode: common.NATModeSingle,
					},
				},
			},
		},
		state: &NetworkDeploymentState{
			PrivateSubnetIds: []string{"subnet-priv-1", "subnet-priv-2"},
		},
	}
	result := &AuditResult{Observed: ObservedNetworkState{
		NATEIPs: []state.AWSDeployResource{
			{ID: "eipalloc-1"},
			{ID: "eipalloc-2"},
		},
		NATGateways: []state.AWSDeployResource{
			{ID: "nat-1"},
			{ID: "nat-2"},
		},
		PrivateRouteTables: []state.AWSDeployResource{
			{ID: "rtb-1"},
			{ID: "rtb-2"},
		},
	}}

	if !d.needsNATTopologyReconcile(result) {
		t.Fatal("expected surplus topology to be rebuilt to the planned count")
	}
}
