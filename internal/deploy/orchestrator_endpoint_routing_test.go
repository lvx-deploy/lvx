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

package deploy

import (
	"testing"

	"lvx-deploy/internal/planner"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/state"
)

func TestEndpointNeedsRoutingInfraDeploy_StaleActive(t *testing.T) {
	o := orchestratorWithStaleEndpoint(nil)
	ept := o.Project.Endpoints[0]
	if !o.endpointNeedsRoutingInfraDeploy(ept) {
		t.Fatal("expected stale ACTIVE endpoint to need routing infra deploy")
	}
	if o.endpointNeedsMetadataOnlyUpdate(ept) {
		t.Fatal("stale endpoint must not be metadata-only update")
	}
	if !o.endpointNeedsPreServiceRoutingDeploy(ept) {
		t.Fatal("expected pre-service routing deploy for stale ACTIVE endpoint")
	}
}

func TestEndpointNeedsMetadataOnlyUpdate_PlanRename(t *testing.T) {
	const tg = "arn:tg-srv-1"
	o := &Orchestrator{
		Project: &types.Project{
			Services: []types.Service{{
				ID: "srv-1",
				State: types.ServiceState{
					DeployJournal: &state.AWSDeployJournal{
						Resources: map[string]state.AWSDeployResource{
							types.ResourceKeyServiceTG: {ARN: tg},
						},
					},
				},
			}},
			Endpoints: []types.Endpoint{{
				ID:       "ept-1",
				OnDeploy: common.ActionUpdate,
				Plan:     types.EndpointConfig{Name: "new-name", ServiceID: "srv-1"},
			}},
		},
		StateProject: testObserved(&types.Project{
			Network: networkEdgeReady(testListenerNew, testALBNewDNS),
			Endpoints: []types.Endpoint{{
				ID: "ept-1",
				State: state.Endpoint{
					Status: state.EndpointStatusActive,
					AWS: &state.EndpointAWS{
						ListenerARN:     testListenerNew,
						ListenerRuleARN: testRuleOld,
						TargetGroupARN:  tg,
						TargetHostname:  testALBNewDNS,
						URL:             "http://" + testALBNewDNS + "/",
					},
				},
			}},
		}),
	}
	attachTestWorkspace(o, nil)
	ept := o.Project.Endpoints[0]
	if !o.endpointNeedsMetadataOnlyUpdate(ept) {
		t.Fatal("expected metadata-only update when routing is current")
	}
	if o.endpointNeedsPreServiceRoutingDeploy(ept) {
		t.Fatal("metadata-only update should not run pre-service routing deploy")
	}
}

func TestEndpointScheduledForRewire(t *testing.T) {
	o := orchestratorWithStaleEndpoint(&planner.ExecutionPlan{
		Diff: &planner.DiffResult{
			Endpoints: planner.EndpointDiff{
				ToRewire: []types.Endpoint{{ID: "ept-1"}},
			},
		},
	})
	if !o.endpointScheduledForRewire("ept-1") {
		t.Fatal("expected endpoint in ToRewire")
	}
}

func TestHasEndpointDeployPhaseWork_IncludesRewire(t *testing.T) {
	o := &Orchestrator{
		ExecutionPlan: &planner.ExecutionPlan{
			Diff: &planner.DiffResult{
				Endpoints: planner.EndpointDiff{
					ToRewire: []types.Endpoint{{ID: "ept-1"}},
				},
			},
		},
		Project: &types.Project{},
	}
	if !o.hasEndpointDeployPhaseWork() {
		t.Fatal("expected deploy phase work when ToRewire is set")
	}
}

func orchestratorWithStaleEndpoint(execPlan *planner.ExecutionPlan) *Orchestrator {
	return &Orchestrator{
		ExecutionPlan: execPlan,
		Project: &types.Project{
			Endpoints: []types.Endpoint{{
				ID:   "ept-1",
				Plan: types.EndpointConfig{Name: "tiny_e", ServiceID: "srv-1"},
			}},
		},
		StateProject: testObserved(&types.Project{
			Network: networkEdgeReady(testListenerNew, testALBNewDNS),
			Endpoints: []types.Endpoint{{
				ID: "ept-1",
				State: state.Endpoint{
					Status: state.EndpointStatusActive,
					AWS: &state.EndpointAWS{
						ListenerARN:     testListenerOld,
						ListenerRuleARN: testRuleOld,
						TargetHostname:  testALBOldDNS,
						URL:             "http://" + testALBOldDNS + "/",
					},
				},
			}},
		}),
	}
}

func networkEdgeReady(httpListener, albDNS string) *types.Network {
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
