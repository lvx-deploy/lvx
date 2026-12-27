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

func TestEndpointNeedsRoutingInfraDeploy_ServiceRetarget(t *testing.T) {
	const tgOld = "arn:tg-old"
	const tgNew = "arn:tg-new"

	o := &Orchestrator{
		Project: &types.Project{
			Services: []types.Service{{
				ID: "srv-new",
				State: types.ServiceState{
					DeployJournal: &state.AWSDeployJournal{
						Resources: map[string]state.AWSDeployResource{
							types.ResourceKeyServiceTG: {ARN: tgNew},
						},
					},
				},
			}},
			Endpoints: []types.Endpoint{{
				ID:       "ept-1",
				OnDeploy: common.ActionUpdate,
				Plan:     types.EndpointConfig{Name: "public", ServiceID: "srv-new"},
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
						TargetGroupARN:  tgOld,
						TargetHostname:  testALBNewDNS,
						URL:             "http://" + testALBNewDNS + "/",
					},
				},
			}},
		}),
	}
	attachTestWorkspace(o, nil)

	ept := o.Project.Endpoints[0]
	if !o.endpointNeedsServiceTargetRetarget(ept) {
		t.Fatal("expected service target retarget")
	}
	if !o.endpointNeedsRoutingInfraDeploy(ept) {
		t.Fatal("expected routing infra deploy for service retarget")
	}
	if o.endpointNeedsMetadataOnlyUpdate(ept) {
		t.Fatal("service retarget must not be metadata-only")
	}
	if o.endpointNeedsPreServiceRoutingDeploy(ept) {
		t.Fatal("service retarget must not run pre-service routing (waits for services phase)")
	}
}

func TestBuildOperations_EndpointServiceRetargetOpName(t *testing.T) {
	const tgOld = "arn:tg-old"
	const tgNew = "arn:tg-new"

	planProj := &types.Project{
		Services: []types.Service{{
			ID: "srv-new",
			State: types.ServiceState{
				DeployJournal: &state.AWSDeployJournal{
					Resources: map[string]state.AWSDeployResource{
						types.ResourceKeyServiceTG: {ARN: tgNew},
					},
				},
			},
		}},
		Endpoints: []types.Endpoint{{
			ID:       "ept-1",
			OnDeploy: common.ActionUpdate,
			Plan:     types.EndpointConfig{Name: "public", ServiceID: "srv-new"},
		}},
	}
	stateProj := &types.Project{
		Network: networkEdgeReady(testListenerNew, testALBNewDNS),
		Endpoints: []types.Endpoint{{
			ID: "ept-1",
			State: state.Endpoint{
				Status: state.EndpointStatusActive,
				AWS: &state.EndpointAWS{
					TargetGroupARN: tgOld,
				},
			},
		}},
	}

	ops := planner.NewPlanner(planProj, stateProj).BuildOperations()
	var found bool
	for _, op := range ops {
		if op.ComponentType != common.ComponentKindEndpoint || op.ComponentID != "ept-1" {
			continue
		}
		if op.Action != common.ActionUpdate || op.Rewire {
			t.Fatalf("want endpoint retarget as a plain UPDATE, got %+v", op)
		}
		found = true
	}
	if !found {
		t.Fatal("expected endpoint update operation")
	}
}
