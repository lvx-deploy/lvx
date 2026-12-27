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

package network

import "testing"

func TestStateBackfillResourceKind_PrivateRouteTable(t *testing.T) {
	d := &Deployer{state: &NetworkDeploymentState{
		PrivateRouteTableIds: []string{"rtb-private-1"},
		NatGatewayIds:        []string{"nat-1"},
		NatEIPAllocationIds:  []string{"eipalloc-1"},
	}}

	kind, ok := d.stateBackfillResourceKind("rtb-private-1")
	if !ok || kind != "route_table" {
		t.Fatalf("private route table backfill = %q, %v", kind, ok)
	}
	kind, ok = d.stateBackfillResourceKind("nat-1")
	if !ok || kind != "nat_gateway" {
		t.Fatalf("nat gateway backfill = %q, %v", kind, ok)
	}
	kind, ok = d.stateBackfillResourceKind("eipalloc-1")
	if !ok || kind != "nat_eip" {
		t.Fatalf("nat eip backfill = %q, %v", kind, ok)
	}
}
