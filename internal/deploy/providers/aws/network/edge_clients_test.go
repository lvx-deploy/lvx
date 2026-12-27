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
	"context"
	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	ec2types "github.com/aws/aws-sdk-go-v2/service/ec2/types"
	"lvx-deploy/internal/types"
	"testing"
)

type fakeEdgeEC2 struct {
	EC2EdgeAPI
	allocation, subnet, route string
}

func (f *fakeEdgeEC2) AllocateAddress(context.Context, *ec2.AllocateAddressInput, ...func(*ec2.Options)) (*ec2.AllocateAddressOutput, error) {
	return &ec2.AllocateAddressOutput{AllocationId: aws.String("eip-test")}, nil
}
func (f *fakeEdgeEC2) CreateNatGateway(_ context.Context, in *ec2.CreateNatGatewayInput, _ ...func(*ec2.Options)) (*ec2.CreateNatGatewayOutput, error) {
	f.allocation = aws.ToString(in.AllocationId)
	f.subnet = aws.ToString(in.SubnetId)
	return &ec2.CreateNatGatewayOutput{NatGateway: &ec2types.NatGateway{NatGatewayId: aws.String("nat-test")}}, nil
}
func (f *fakeEdgeEC2) DescribeNatGateways(context.Context, *ec2.DescribeNatGatewaysInput, ...func(*ec2.Options)) (*ec2.DescribeNatGatewaysOutput, error) {
	return &ec2.DescribeNatGatewaysOutput{NatGateways: []ec2types.NatGateway{{State: ec2types.NatGatewayStateAvailable}}}, nil
}
func (f *fakeEdgeEC2) CreateRoute(_ context.Context, in *ec2.CreateRouteInput, _ ...func(*ec2.Options)) (*ec2.CreateRouteOutput, error) {
	f.route = aws.ToString(in.NatGatewayId)
	return &ec2.CreateRouteOutput{}, nil
}

func TestEdgeNATUsesInjectedRegionalEC2(t *testing.T) {
	fake := &fakeEdgeEC2{}
	provider := &networkRegionProvider{region: "us-west-2"}
	d := NewDeployer(provider, types.Network{}, func(region string) (Clients, error) {
		if region != "us-west-2" {
			t.Fatalf("region=%q", region)
		}
		return Clients{EC2Edge: fake}, nil
	})
	d.state.PublicSubnetIds = []string{"subnet-test"}
	d.state.PrivateRouteTableIds = []string{"rt-test"}
	if err := d.createNATEIP(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := d.createNATGateway(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := d.attachNATRoutesPrivate(context.Background()); err != nil {
		t.Fatal(err)
	}
	if fake.allocation != "eip-test" || fake.subnet != "subnet-test" || fake.route != "nat-test" {
		t.Fatalf("fake=%+v", fake)
	}
}
