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
	"lvx-deploy/internal/types/state"
)

func TestExtendEndpointDiffForStaleRouting_QueuesRewire(t *testing.T) {
	net := testNetworkEdge(testHTTPListenerNew, testALBNewDNS)
	eptPlan := types.Endpoint{
		ID:   "ept-1",
		Plan: types.EndpointConfig{Name: "tiny_e", ServiceID: "srv-1"},
	}
	eptState := types.Endpoint{
		ID: eptPlan.ID,
		State: state.Endpoint{
			Status: state.EndpointStatusActive,
			AWS: &state.EndpointAWS{
				ListenerARN:     testHTTPListenerOld,
				ListenerRuleARN: testHTTPRuleOld,
				TargetHostname:  testALBOldDNS,
				URL:             "http://" + testALBOldDNS + "/",
			},
		},
	}

	diff := &DiffResult{
		Plan:  &types.Project{Endpoints: []types.Endpoint{eptPlan}, Network: planNetworkEdgeEnabled()},
		State: &types.Project{Network: net, Endpoints: []types.Endpoint{eptState}},
	}
	extendEndpointDiffForStaleRouting(diff)

	if len(diff.Endpoints.ToRewire) != 1 {
		t.Fatalf("ToRewire=%d, want 1", len(diff.Endpoints.ToRewire))
	}
	if diff.Endpoints.ToRewire[0].ID != "ept-1" {
		t.Fatalf("rewire id=%q", diff.Endpoints.ToRewire[0].ID)
	}
}

func TestBuildOperations_StaleEndpointRewireBeforeServiceUpdate(t *testing.T) {
	net := testStateNetwork(state.NetworkStatusReady)
	net.State.AWS.Edge = &types.NetworkStateAWSEdge{
		LoadBalancer: &types.NetworkStateAWSLoadBalancer{DNSName: testALBNewDNS},
		Listeners: []types.NetworkStateAWSListener{
			{ARN: testHTTPListenerNew, Port: 80, Protocol: "HTTP"},
		},
	}

	planProj := &types.Project{
		Network: testPlanNetwork(true),
		Services: []types.Service{{
			ID:       "srv-1",
			OnDeploy: common.ActionUpdate,
			Plan:     types.ServiceConfig{Name: "tiny-s"},
		}},
		Endpoints: []types.Endpoint{{
			ID:   "ept-1",
			Plan: types.EndpointConfig{Name: "tiny_e", ServiceID: "srv-1"},
		}},
	}
	stateProj := &types.Project{
		Network: net,
		Services: []types.Service{{
			ID:    "srv-1",
			State: types.ServiceState{Status: state.ServiceStatusError},
		}},
		Endpoints: []types.Endpoint{{
			ID: "ept-1",
			State: state.Endpoint{
				Status: state.EndpointStatusActive,
				AWS: &state.EndpointAWS{
					ListenerARN:     testHTTPListenerOld,
					ListenerRuleARN: testHTTPRuleOld,
					TargetHostname:  testALBOldDNS,
					URL:             "http://" + testALBOldDNS + "/",
				},
			},
		}},
	}

	ops := NewPlanner(planProj, stateProj).BuildOperations()
	var rewireIdx, svcIdx = -1, -1
	for i, op := range ops {
		switch {
		case op.ComponentType == common.ComponentKindEndpoint && op.ComponentID == "ept-1":
			rewireIdx = i
		case op.ComponentType == common.ComponentKindService && op.ComponentID == "srv-1":
			svcIdx = i
		}
	}
	if rewireIdx < 0 || svcIdx < 0 {
		t.Fatalf("rewire=%d service=%d ops=%+v", rewireIdx, svcIdx, ops)
	}
	if rewireIdx >= svcIdx {
		t.Fatalf("want endpoint rewire before service update, got rewire=%d service=%d", rewireIdx, svcIdx)
	}
	if !ops[rewireIdx].Rewire {
		t.Fatalf("want endpoint op marked Rewire, got %+v", ops[rewireIdx])
	}
}

const (
	testHTTPListenerOld = "arn:aws:elasticloadbalancing:us-west-2:123:listener/app/old/abc/111"
	testHTTPListenerNew = "arn:aws:elasticloadbalancing:us-west-2:123:listener/app/new/def/222"
	testHTTPRuleOld     = "arn:aws:elasticloadbalancing:us-west-2:123:listener-rule/app/old/abc/111/aaa"
	testALBOldDNS       = "lvx-prj-test1234-edge-alb-427811303.us-west-2.elb.amazonaws.com"
	testALBNewDNS       = "lvx-prj-test1234-edge-alb-782687449.us-west-2.elb.amazonaws.com"
)

func testNetworkEdge(httpListener, albDNS string) *types.Network {
	return &types.Network{
		State: types.NetworkState{
			Status: state.NetworkStatusReady,
			AWS: &types.NetworkStateAWS{
				Edge: &types.NetworkStateAWSEdge{
					LoadBalancer: &types.NetworkStateAWSLoadBalancer{DNSName: albDNS},
					Listeners: []types.NetworkStateAWSListener{
						{ARN: httpListener, Port: 80, Protocol: "HTTP"},
					},
				},
			},
		},
	}
}

func planNetworkEdgeEnabled() *types.Network {
	return testPlanNetwork(true)
}
