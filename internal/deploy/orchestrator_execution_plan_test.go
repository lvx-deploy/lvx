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
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

func TestOrchestrator_ImageOnlyPlanSkipsNetworkFoundation(t *testing.T) {
	enabled := true
	planProj := &plan.Project{
		ID: "prj-test",
		Provider: plan.Provider{
			AWS: &plan.ProviderAWS{Region: "us-west-2"},
		},
		Images: []plan.Image{{
			Component: plan.Component{
				ID:       "img-test",
				OnDeploy: common.ActionCreate,
			},
			ModelID:      "mdl-test",
			InstanceType: "g5.xlarge",
			Resolved: &plan.ImageResolution{
				Runtime: plan.ImageRuntimeSnapshot{
					Type:   plan.RuntimeTypeVLLM,
					Digest: "sha256:abc",
				},
			},
		}},
		Network: plan.Network{
			Foundation: plan.NetworkFoundation{
				Enabled:   &enabled,
				Cidr:      "10.77.0.0/16",
				ZoneCount: 2,
			},
		},
	}
	stateProj := &state.Project{
		ID: "prj-test",
		Provider: state.ProjectProvider{
			AWS: &state.ProviderAWS{
				Storage: state.Storage{BucketName: "bucket"},
			},
		},
		Network: state.Network{
			Status: state.NetworkStatusFoundationReady,
			AWS: &state.NetworkAWS{
				Foundation: state.NetworkAWSFoundation{
					Readiness: state.NetworkFoundationReadiness{
						PublicRouting: state.PublicRoutingReady,
					},
					VPC:     state.NetworkVPC{ID: "vpc-1"},
					IGW:     state.NetworkIGW{ID: "igw-1"},
					AZCount: 2,
					Subnets: []state.NetworkSubnet{
						{ID: "subnet-1", Public: true},
						{ID: "subnet-2", Public: true},
					},
					RouteTables: []state.NetworkRouteTable{
						{ID: "rtb-1", Public: true},
					},
				},
			},
		},
	}

	o, err := NewOrchestrator(planProj, stateProj)
	if err != nil {
		t.Fatal(err)
	}

	execPlan, err := o.BuildExecutionPlan(planner.ExecutionPlanOptions{
		Mode: planner.PlanModeLocal,
	})
	if err != nil {
		t.Fatal(err)
	}
	if execPlan.HasNetworkFoundationWork() {
		t.Fatal("image-only plan should not include network foundation work")
	}
	o.ExecutionPlan = execPlan
	if o.ExecutionPlan.HasNetworkFoundationWork() {
		t.Fatal("expected no foundation work in execution plan")
	}
}
