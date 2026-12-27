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

func TestStagingPublicSubnetIDsFromNetwork(t *testing.T) {
	network := &types.Network{
		State: types.NetworkState{
			Status: types.NetworkStatusFoundationReady,
			AWS: &types.NetworkStateAWS{
				Foundation: types.NetworkStateAWSFoundation{
					Readiness: types.NetworkStateAWSFoundationReadiness{
						PublicRouting: state.PublicRoutingReady,
					},
					Subnets: []types.NetworkStateAWSSubnet{
						{ID: "subnet-a", Public: true, AvailabilityZone: "us-west-2a"},
						{ID: "subnet-b", Public: true, AvailabilityZone: "us-west-2b"},
						{ID: "subnet-private", Public: false},
						{ID: "subnet-a", Public: true}, // duplicate
					},
				},
			},
		},
	}

	ids, err := StagingPublicSubnetIDsFromNetwork(network)
	if err != nil {
		t.Fatalf("StagingPublicSubnetIDsFromNetwork: %v", err)
	}
	if len(ids) != 2 || ids[0] != "subnet-a" || ids[1] != "subnet-b" {
		t.Fatalf("ids = %v, want [subnet-a subnet-b]", ids)
	}

	first, err := StagingSubnetFromNetwork(network)
	if err != nil {
		t.Fatalf("StagingSubnetFromNetwork: %v", err)
	}
	if first != "subnet-a" {
		t.Fatalf("first subnet = %q, want subnet-a", first)
	}
}
