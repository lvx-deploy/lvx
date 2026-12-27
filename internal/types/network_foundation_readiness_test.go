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

package types

import (
	"testing"

	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

func TestFoundationPublicRoutingReady(t *testing.T) {
	n := &Network{
		State: NetworkState{
			AWS: &NetworkStateAWS{
				Foundation: NetworkStateAWSFoundation{
					Readiness: NetworkStateAWSFoundationReadiness{
						PublicRouting: state.PublicRoutingReady,
					},
				},
			},
		},
	}
	if !FoundationPublicRoutingReady(n) {
		t.Fatal("expected ready")
	}
}

func TestFoundationRepairNeededLocal_Degraded(t *testing.T) {
	n := &Network{
		Plan: NetworkConfig{
			Foundation: NetworkFoundationConfig{
				Enabled: true,
				CIDR:    "10.77.0.0/16",
			},
		},
		State: NetworkState{
			Status: NetworkStatusFoundationReady,
			AWS: &NetworkStateAWS{
				Foundation: NetworkStateAWSFoundation{
					Readiness: NetworkStateAWSFoundationReadiness{
						PublicRouting: state.PublicRoutingDegraded,
					},
					VPC: NetworkStateAWSVPC{ID: "vpc-1"},
					IGW: NetworkStateAWSIGW{ID: "igw-1"},
				},
			},
		},
	}
	if !FoundationRepairNeededLocal(n) {
		t.Fatal("expected repair needed when degraded")
	}
}

func TestMaterializeFoundationSkeleton_PendingNodes(t *testing.T) {
	n := &Network{
		Plan: NetworkConfig{
			Foundation: NetworkFoundationConfig{
				Enabled:   true,
				CIDR:      "10.77.0.0/16",
				ZoneCount: 2,
			},
		},
	}
	MaterializeFoundationSkeleton(n)
	if n.State.AWS == nil {
		t.Fatal("expected aws state")
	}
	if n.State.AWS.Foundation.VPC.Status != state.ResourceNodeStatusPending {
		t.Fatalf("vpc status = %q", n.State.AWS.Foundation.VPC.Status)
	}
	if len(filterPublicSubnets(n.State.AWS.Foundation.Subnets)) != 2 {
		t.Fatalf("subnets = %d", len(filterPublicSubnets(n.State.AWS.Foundation.Subnets)))
	}
	if n.State.AWS.Foundation.Readiness.PublicRouting != state.PublicRoutingPending {
		t.Fatalf("readiness = %q", n.State.AWS.Foundation.Readiness.PublicRouting)
	}
}

func TestNetworkFoundationComplete_RequiresReadiness(t *testing.T) {
	n := &Network{
		State: NetworkState{
			Status: NetworkStatusFoundationReady,
		},
	}
	if NetworkFoundationComplete(n) {
		t.Fatal("expected incomplete without readiness")
	}
}

func TestFoundationDeployNeeded_CreateIntent(t *testing.T) {
	n := &Network{
		Plan: NetworkConfig{
			Foundation: NetworkFoundationConfig{
				Enabled:   true,
				OnDeploy:  common.ActionCreate,
				CIDR:      plan.DefaultNetworkCIDR,
				ZoneCount: plan.DefaultNetworkZoneCount,
			},
		},
	}
	if !n.FoundationDeployNeeded() {
		t.Fatal("expected create intent to need deploy")
	}
}
