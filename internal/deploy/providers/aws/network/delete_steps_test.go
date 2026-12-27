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

import (
	"testing"

	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/state"
)

func TestDeleteStepOrder_PrivateSubnetsBeforePublic(t *testing.T) {
	order := types.NetworkSteps.Order(types.StepSequenceDeleteApply)
	privIdx, pubIdx := -1, -1
	for i, key := range order {
		switch key {
		case types.StepAWSDeleteSubnetsPrivate:
			privIdx = i
		case types.StepAWSDeleteSubnetsPublic:
			pubIdx = i
		}
	}
	if privIdx < 0 || pubIdx < 0 {
		t.Fatalf("expected private and public subnet delete steps, got %#v", order)
	}
	if privIdx > pubIdx {
		t.Fatalf("private subnet delete must run before public, got order %#v", order)
	}
}

func TestBuildStepReadiness_PublicSubnetDeleteIndependentFromPrivate(t *testing.T) {
	readiness := buildStepReadiness(ExpectedTopology{}, ObservedNetworkState{
		PrivateSubnets: []state.AWSDeployResource{{ID: "subnet-private-1"}},
	}, false)
	if !readiness[types.StepAWSDeleteSubnetsPublic] {
		t.Fatal("expected public subnet delete step ready when only public subnets are gone")
	}
	if readiness[types.StepAWSDeleteSubnetsPrivate] {
		t.Fatal("expected private subnet delete step pending while private subnets remain")
	}
}

func TestInternetGatewayDeleteReady_FoundationDelete(t *testing.T) {
	readiness := buildStepReadiness(ExpectedTopology{}, ObservedNetworkState{
		IGW: state.AWSDeployResource{ID: "igw-canonical"},
		ManagedInternetGateways: []state.AWSDeployResource{
			{ID: "igw-surplus"},
		},
	}, true)
	if readiness[types.StepAWSDetachDeleteIGW] {
		t.Fatal("expected IGW delete pending while surplus gateways remain")
	}

	readiness = buildStepReadiness(ExpectedTopology{}, ObservedNetworkState{}, true)
	if !readiness[types.StepAWSDetachDeleteIGW] {
		t.Fatal("expected IGW delete ready when no managed gateways remain")
	}
}

func TestInternetGatewayIDsForDelete_FoundationUsesManagedList(t *testing.T) {
	d := &Deployer{
		network: types.Network{
			Plan: types.NetworkConfig{
				Foundation: types.NetworkFoundationConfig{OnDeploy: common.ActionDelete},
			},
		},
		state: &NetworkDeploymentState{
			InternetGatewayId:         "igw-canonical",
			ManagedInternetGatewayIds: []string{"igw-canonical", "igw-surplus"},
		},
	}
	ids := internetGatewayIDsForDelete(d)
	if len(ids) != 2 || ids[1] != "igw-surplus" {
		t.Fatalf("ids = %#v", ids)
	}
}

func TestSecurityGroupsDeleteReady_FoundationDelete(t *testing.T) {
	readiness := buildStepReadiness(ExpectedTopology{}, ObservedNetworkState{
		ManagedSecurityGroups: []state.AWSDeployResource{
			{ID: "sg-worker-1"},
		},
	}, true)
	if readiness[types.StepAWSDeleteSecurityGroups] {
		t.Fatal("expected security group delete pending while worker groups remain")
	}

	readiness = buildStepReadiness(ExpectedTopology{}, ObservedNetworkState{}, true)
	if !readiness[types.StepAWSDeleteSecurityGroups] {
		t.Fatal("expected security group delete ready when no managed groups remain")
	}
}

func TestSecurityGroupIDsForDelete_FoundationUsesManagedList(t *testing.T) {
	d := &Deployer{
		network: types.Network{
			Plan: types.NetworkConfig{
				Foundation: types.NetworkFoundationConfig{OnDeploy: common.ActionDelete},
			},
		},
		state: &NetworkDeploymentState{
			ManagedSecurityGroupIds: []string{"sg-worker-1", "sg-worker-2"},
			BaseSGId:                "sg-base",
		},
	}
	ids := securityGroupIDsForDelete(d)
	if len(ids) != 3 || ids[0] != "sg-worker-1" {
		t.Fatalf("ids = %#v", ids)
	}
}

func TestHydrateSubnetIDsFromNetworkState(t *testing.T) {
	d := &Deployer{
		state: &NetworkDeploymentState{},
		network: types.Network{
			State: types.NetworkState{
				AWS: &types.NetworkStateAWS{
					Foundation: types.NetworkStateAWSFoundation{
						Subnets: []types.NetworkStateAWSSubnet{
							{ID: "subnet-public-1", Public: true},
							{ID: "subnet-private-1", Public: false},
							{ID: "subnet-private-2", Public: false},
						},
					},
				},
			},
		},
	}

	d.hydrateSubnetIDsFromNetworkState()

	if len(d.state.PublicSubnetIds) != 1 || d.state.PublicSubnetIds[0] != "subnet-public-1" {
		t.Fatalf("public subnets = %#v", d.state.PublicSubnetIds)
	}
	if len(d.state.PrivateSubnetIds) != 2 {
		t.Fatalf("private subnets = %#v", d.state.PrivateSubnetIds)
	}
}
