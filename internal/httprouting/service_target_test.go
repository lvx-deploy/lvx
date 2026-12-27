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

package httprouting

import (
	"testing"

	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/state"
)

func TestEndpointServiceTargetDrift(t *testing.T) {
	const tgOld = "arn:tg-old"
	const tgNew = "arn:tg-new"

	serviceWithTG := func(id, tg string) types.Service {
		return types.Service{
			ID: id,
			State: types.ServiceState{
				Status: state.ServiceStatusActive,
				DeployJournal: &state.AWSDeployJournal{
					Resources: map[string]state.AWSDeployResource{
						types.ResourceKeyServiceTG: {ARN: tg},
					},
				},
			},
		}
	}

	plan := &types.Project{
		Services: []types.Service{
			serviceWithTG("srv-new", tgNew),
		},
		Endpoints: []types.Endpoint{{
			ID:   "ept-1",
			Plan: types.EndpointConfig{ServiceID: "srv-new"},
		}},
	}
	stateProj := &types.Project{
		Services: []types.Service{
			serviceWithTG("srv-old", tgOld),
			serviceWithTG("srv-new", tgNew),
		},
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

	if !EndpointServiceTargetDrift(plan, stateProj, plan.Endpoints[0]) {
		t.Fatal("expected drift when plan service TG differs from persisted endpoint TG")
	}

	stateProj.Endpoints[0].State.AWS.TargetGroupARN = tgNew
	if EndpointServiceTargetDrift(plan, stateProj, plan.Endpoints[0]) {
		t.Fatal("expected no drift when persisted TG matches linked service")
	}
}

func TestEndpointServiceTargetDrift_UndeployedEndpoint(t *testing.T) {
	plan := &types.Project{
		Endpoints: []types.Endpoint{{
			ID:   "ept-1",
			Plan: types.EndpointConfig{ServiceID: "srv-1"},
		}},
	}
	stateProj := &types.Project{
		Endpoints: []types.Endpoint{{ID: "ept-1"}},
	}
	if EndpointServiceTargetDrift(plan, stateProj, plan.Endpoints[0]) {
		t.Fatal("expected no drift for undeployed endpoint")
	}
}
