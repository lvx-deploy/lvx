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

package aws

import (
	"testing"

	"lvx-deploy/internal/types/state"
)

func TestNetworkResourcesFromState(t *testing.T) {
	sp := state.Project{
		Network: state.Network{
			Status: state.NetworkStatusFoundationReady,
			AWS: &state.NetworkAWS{
				Foundation: state.NetworkAWSFoundation{
					VPC: state.NetworkVPC{ID: "vpc-1"},
					IGW: state.NetworkIGW{ID: "igw-1"},
					RouteTables: []state.NetworkRouteTable{
						{ID: "rtb-public", Public: true},
						{ID: "rtb-private", Public: false},
					},
				},
				Edge: state.NetworkAWSEdge{
					Listeners: []state.NetworkListener{
						{ARN: "arn:listener:http", Port: 80, Protocol: "HTTP"},
						{ARN: "arn:listener:https", Port: 443, Protocol: "HTTPS"},
					},
				},
			},
		},
	}

	got := NetworkResourcesFromState(sp)
	if got.VPCID != "vpc-1" {
		t.Fatalf("vpc = %q", got.VPCID)
	}
	if got.InternetGatewayID != "igw-1" {
		t.Fatalf("igw = %q", got.InternetGatewayID)
	}
	if !got.HasRouteTable("rtb-public") || !got.HasRouteTable("rtb-private") {
		t.Fatalf("route tables = %v", got.RouteTableIDs)
	}
	if got.HasRouteTable("rtb-other") {
		t.Fatal("expected rtb-other to be unknown")
	}
	if got.HTTPSListenerARN != "arn:listener:https" {
		t.Fatalf("HTTPSListenerARN = %q", got.HTTPSListenerARN)
	}
}
