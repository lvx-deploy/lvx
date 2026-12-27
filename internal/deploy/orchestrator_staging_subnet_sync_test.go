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

	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/state"
)

func TestSyncProjectNetworkState_StagingWorkerSeesAllPublicSubnets(t *testing.T) {
	stateSubnets := []types.NetworkStateAWSSubnet{
		{ID: "subnet-a", Public: true, AvailabilityZone: "us-west-2a"},
		{ID: "subnet-b", Public: true, AvailabilityZone: "us-west-2b"},
		{ID: "subnet-c", Public: true, AvailabilityZone: "us-west-2c"},
	}
	o := &Orchestrator{
		Project: &types.Project{
			Network: &types.Network{
				State: types.NetworkState{
					Status: types.NetworkStatusFoundationReady,
					AWS: &types.NetworkStateAWS{
						Foundation: types.NetworkStateAWSFoundation{
							Readiness: types.NetworkStateAWSFoundationReadiness{
								PublicRouting: state.PublicRoutingPending,
							},
							Subnets: []types.NetworkStateAWSSubnet{
								{ID: "subnet-a", Public: true},
							},
						},
					},
				},
			},
		},
		StateProject: testObserved(&types.Project{
			Network: &types.Network{
				State: types.NetworkState{
					Status: types.NetworkStatusFoundationReady,
					AWS: &types.NetworkStateAWS{
						Foundation: types.NetworkStateAWSFoundation{
							Readiness: types.NetworkStateAWSFoundationReadiness{
								PublicRouting: state.PublicRoutingReady,
							},
							Subnets: stateSubnets,
						},
					},
				},
			},
		}),
	}
	attachTestWorkspace(o, nil)

	_, err := StagingPublicSubnetIDsFromNetwork(o.Project.Network)
	if err == nil {
		t.Fatal("expected stale project network to fail public routing precheck before sync")
	}

	o.refreshNetworkView()

	ids, err := StagingPublicSubnetIDsFromNetwork(o.Project.Network)
	if err != nil {
		t.Fatalf("after sync: %v", err)
	}
	if len(ids) != 3 {
		t.Fatalf("subnet ids = %v, want 3 public subnets for worker failover", ids)
	}
}
