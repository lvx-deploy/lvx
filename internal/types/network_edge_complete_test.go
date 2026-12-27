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

import "testing"

func TestNetworkEdgeComplete_StatusReady(t *testing.T) {
	n := &Network{State: NetworkState{Status: NetworkStatusReady}}
	if !NetworkEdgeComplete(n) {
		t.Fatal("expected READY status to be edge-complete")
	}
}

func TestNetworkEdgeComplete_ALBPresentAfterStatusDemotion(t *testing.T) {
	n := &Network{
		State: NetworkState{
			Status: NetworkStatusFoundationReady,
			AWS: &NetworkStateAWS{
				Edge: &NetworkStateAWSEdge{
					LoadBalancer: &NetworkStateAWSLoadBalancer{
						ARN: "arn:aws:elasticloadbalancing:us-west-2:123:loadbalancer/app/x/y",
					},
				},
			},
		},
	}
	if !NetworkEdgeComplete(n) {
		t.Fatal("expected edge ALB presence to count as complete after foundation repair demotion")
	}
	if !NetworkEdgeResourcesPresent(n) {
		t.Fatal("expected resources present")
	}
}

func TestNetworkEdgeComplete_FoundationOnly(t *testing.T) {
	n := &Network{State: NetworkState{Status: NetworkStatusFoundationReady}}
	if NetworkEdgeComplete(n) {
		t.Fatal("expected foundation-only network not edge-complete")
	}
}

func TestEdgeDeployNeeded_NoRecreateWhenALBPresent(t *testing.T) {
	n := &Network{
		Plan: NetworkConfig{
			Edge: NetworkEdgeConfig{Enabled: true},
		},
		State: NetworkState{
			Status: NetworkStatusFoundationReady,
			AWS: &NetworkStateAWS{
				Edge: &NetworkStateAWSEdge{
					LoadBalancer: &NetworkStateAWSLoadBalancer{ARN: "arn:alb"},
				},
			},
		},
	}
	if n.EdgeDeployNeeded() {
		t.Fatal("expected no edge recreate when ALB already present")
	}
}
