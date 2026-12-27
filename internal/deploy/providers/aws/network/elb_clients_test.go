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
	"github.com/aws/aws-sdk-go-v2/service/elasticloadbalancingv2"
	elbtypes "github.com/aws/aws-sdk-go-v2/service/elasticloadbalancingv2/types"
	"lvx-deploy/internal/types"
	"testing"
)

type fakeALBSubnets struct{ EC2EdgeAPI }

func (*fakeALBSubnets) DescribeSubnets(context.Context, *ec2.DescribeSubnetsInput, ...func(*ec2.Options)) (*ec2.DescribeSubnetsOutput, error) {
	return &ec2.DescribeSubnetsOutput{Subnets: []ec2types.Subnet{{SubnetId: aws.String("subnet-a"), AvailabilityZone: aws.String("us-west-2a")}, {SubnetId: aws.String("subnet-b"), AvailabilityZone: aws.String("us-west-2b")}}}, nil
}

type fakeNetworkALB struct {
	ELBEdgeAPI
	listenerPort int32
}

func (*fakeNetworkALB) CreateLoadBalancer(context.Context, *elasticloadbalancingv2.CreateLoadBalancerInput, ...func(*elasticloadbalancingv2.Options)) (*elasticloadbalancingv2.CreateLoadBalancerOutput, error) {
	return &elasticloadbalancingv2.CreateLoadBalancerOutput{LoadBalancers: []elbtypes.LoadBalancer{{LoadBalancerArn: aws.String("arn:alb"), DNSName: aws.String("alb.test"), LoadBalancerName: aws.String("alb")}}}, nil
}
func (*fakeNetworkALB) DescribeLoadBalancers(context.Context, *elasticloadbalancingv2.DescribeLoadBalancersInput, ...func(*elasticloadbalancingv2.Options)) (*elasticloadbalancingv2.DescribeLoadBalancersOutput, error) {
	return &elasticloadbalancingv2.DescribeLoadBalancersOutput{LoadBalancers: []elbtypes.LoadBalancer{{State: &elbtypes.LoadBalancerState{Code: elbtypes.LoadBalancerStateEnumActive}}}}, nil
}
func (f *fakeNetworkALB) CreateListener(_ context.Context, in *elasticloadbalancingv2.CreateListenerInput, _ ...func(*elasticloadbalancingv2.Options)) (*elasticloadbalancingv2.CreateListenerOutput, error) {
	f.listenerPort = aws.ToInt32(in.Port)
	return &elasticloadbalancingv2.CreateListenerOutput{Listeners: []elbtypes.Listener{{ListenerArn: aws.String("arn:listener")}}}, nil
}

func TestNetworkALBUsesInjectedRegionalClients(t *testing.T) {
	alb := &fakeNetworkALB{}
	subnets := &fakeALBSubnets{}
	provider := &networkRegionProvider{region: "us-west-2"}
	d := NewDeployer(provider, types.Network{}, func(region string) (Clients, error) {
		if region != "us-west-2" {
			t.Fatalf("region=%q", region)
		}
		return Clients{EC2Edge: subnets, ELBEdge: alb}, nil
	})
	d.state.PublicSubnetIds = []string{"subnet-a", "subnet-b"}
	d.state.ALBSGId = "sg-test"
	if err := d.createLoadBalancer(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := d.createListener(context.Background()); err != nil {
		t.Fatal(err)
	}
	if d.state.LoadBalancerArn != "arn:alb" || d.state.ListenerArn != "arn:listener" || alb.listenerPort != 80 {
		t.Fatalf("state=%+v port=%d", d.state, alb.listenerPort)
	}
}
