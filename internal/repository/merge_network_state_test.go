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

package repository

import (
	"testing"

	"lvx-deploy/internal/types"
	plantypes "lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

func TestMergeProjects_BackfillsNetworkAWSFromJournal(t *testing.T) {
	plan := plantypes.Project{
		ID: "prj-test1234",
		Network: plantypes.Network{
			Foundation: plantypes.NetworkFoundation{
				Cidr:      "10.0.0.0/16",
				ZoneCount: 2,
			},
			Edge: plantypes.NetworkEdge{Enabled: true},
		},
	}
	stateProj := state.Project{
		ID: "prj-test1234",
		Network: state.Network{
			Status: state.NetworkStatusReady,
			AWS: &state.NetworkAWS{
				Foundation: state.NetworkAWSFoundation{
					VPC: state.NetworkVPC{ID: "vpc-123"},
					Subnets: []state.NetworkSubnet{
						{ID: "subnet-pub-0", Public: true},
					},
				},
				DeployJournal: &state.AWSDeployJournal{
					Resources: map[string]state.AWSDeployResource{
						types.ResourceKeyVPC:          {ID: "vpc-123"},
						types.ResourceKeyIGW:          {ID: "igw-123"},
						types.ResourceKeyRouteTable:   {ID: "rtb-123"},
						types.ResourceKeySecGroupALB:  {ID: "sg-alb"},
						types.ResourceKeySecGroupBase: {ID: "sg-base"},
						types.ResourceKeyALB:          {ARN: "arn:alb", DNS: "alb.example.com"},
						types.ResourceKeyListenerHTTP: {ARN: "arn:listener"},
					},
				},
			},
		},
	}

	merged, err := MergeProjects(plan, stateProj)
	if err != nil {
		t.Fatalf("MergeProjects: %v", err)
	}
	if merged.Network == nil || merged.Network.State.AWS == nil {
		t.Fatal("expected network aws state")
	}
	aws := merged.Network.State.AWS
	if aws.Foundation.VPC.CIDR != "10.0.0.0/16" {
		t.Fatalf("vpc cidr = %q", aws.Foundation.VPC.CIDR)
	}
	if aws.Foundation.IGW.ID != "igw-123" {
		t.Fatalf("igw = %q", aws.Foundation.IGW.ID)
	}
	if aws.Edge == nil || aws.Edge.LoadBalancer == nil || aws.Edge.LoadBalancer.DNSName != "alb.example.com" {
		t.Fatalf("edge = %+v", aws.Edge)
	}
}

func TestNetworkStateRoundTrip_PreservesStructuredFields(t *testing.T) {
	runtime := &types.Network{
		State: types.NetworkState{
			Status: state.NetworkStatusReady,
			AWS: &types.NetworkStateAWS{
				Foundation: types.NetworkStateAWSFoundation{
					VPC:               types.NetworkStateAWSVPC{ID: "vpc-123", CIDR: "10.0.0.0/16"},
					AvailabilityZones: []string{"us-west-1a"},
					AZCount:           1,
					Subnets: []types.NetworkStateAWSSubnet{{
						ID: "subnet-1", CIDR: "10.0.0.0/20", AvailabilityZone: "us-west-1a", Public: true,
					}},
					IGW:         types.NetworkStateAWSIGW{ID: "igw-123"},
					RouteTables: []types.NetworkStateAWSRouteTable{{ID: "rtb-123", Public: true}},
				},
				Edge: &types.NetworkStateAWSEdge{
					SecurityGroups: types.NetworkStateAWSSecurityGroups{
						LoadBalancerSGID: "sg-alb",
						BaseSGID:         "sg-base",
					},
					LoadBalancer: &types.NetworkStateAWSLoadBalancer{
						ARN:     "arn:alb",
						DNSName: "alb.example.com",
					},
					Listeners: []types.NetworkStateAWSListener{{ARN: "arn:listener"}},
					WAF: &types.NetworkStateAWSWAF{
						ARN:                 "arn:waf",
						Associated:          true,
						RateLimitPerFiveMin: 2000,
						ChatBodySizePolicy:  "count",
					},
				},
			},
		},
	}

	sn := networkToStateNetwork(runtime)
	if sn.AWS == nil || !stateNetworkEdgePopulated(sn.AWS.Edge) {
		t.Fatal("expected state network with edge")
	}
	if sn.AWS.Foundation.IGW.ID != "igw-123" {
		t.Fatalf("igw = %q", sn.AWS.Foundation.IGW.ID)
	}
	if sn.AWS.Edge.LoadBalancer == nil || sn.AWS.Edge.LoadBalancer.DNSName != "alb.example.com" {
		t.Fatalf("load balancer = %+v", sn.AWS.Edge.LoadBalancer)
	}
	if sn.AWS.Edge.WAF == nil || sn.AWS.Edge.WAF.ARN != "arn:waf" ||
		!sn.AWS.Edge.WAF.Associated || sn.AWS.Edge.WAF.RateLimitPerFiveMin != 2000 {
		t.Fatalf("state waf = %+v", sn.AWS.Edge.WAF)
	}

	loaded := networkStateFromStateNetwork(sn)
	if loaded.AWS == nil || loaded.AWS.Foundation.VPC.CIDR != "10.0.0.0/16" {
		t.Fatalf("loaded aws = %+v", loaded.AWS)
	}
	if loaded.AWS.Edge == nil || loaded.AWS.Edge.WAF == nil ||
		loaded.AWS.Edge.WAF.RateLimitPerFiveMin != 2000 || loaded.AWS.Edge.WAF.ChatBodySizePolicy != "count" {
		t.Fatalf("loaded waf = %+v", loaded.AWS.Edge)
	}
}
