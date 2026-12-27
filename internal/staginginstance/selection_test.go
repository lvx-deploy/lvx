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

package staginginstance

import (
	"testing"

	"lvx-deploy/internal/types"
)

func TestProjectZonesOnlyUsesKnownPublicSubnets(t *testing.T) {
	p := &types.Project{Network: &types.Network{State: types.NetworkState{AWS: &types.NetworkStateAWS{}}}}
	p.Network.State.AWS.Foundation.Subnets = []types.NetworkStateAWSSubnet{
		{ID: "subnet-1", Public: true, AvailabilityZone: "us-west-2a"},
		{ID: "subnet-2", Public: false, AvailabilityZone: "us-west-2b"},
	}
	zones := projectZones(p)
	if len(zones) != 1 || zones[0] != "us-west-2a" {
		t.Fatalf("zones = %v", zones)
	}
	p.Network.State.AWS.Foundation.Subnets = append(p.Network.State.AWS.Foundation.Subnets, types.NetworkStateAWSSubnet{ID: "subnet-3", Public: true})
	if zones := projectZones(p); len(zones) != 0 {
		t.Fatalf("incomplete zones should be unknown, got %v", zones)
	}
}
