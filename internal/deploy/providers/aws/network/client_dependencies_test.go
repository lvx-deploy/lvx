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
	"errors"
	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	ec2types "github.com/aws/aws-sdk-go-v2/service/ec2/types"
	"lvx-deploy/internal/types"
	"testing"
)

type networkRegionProvider struct {
	fakeTagProvider
	region string
}

func (p *networkRegionProvider) Region() string { return p.region }

type fakeNetworkEC2 struct {
	EC2DeleteAPI
	calls int
}

func (f *fakeNetworkEC2) DescribeVpcs(context.Context, *ec2.DescribeVpcsInput, ...func(*ec2.Options)) (*ec2.DescribeVpcsOutput, error) {
	f.calls++
	return &ec2.DescribeVpcsOutput{Vpcs: []ec2types.Vpc{{VpcId: aws.String("vpc-test")}}}, nil
}

type fakeNetworkELB struct{ ELBV2DeleteAPI }
type fakeNetworkS3 struct{ S3DeleteAPI }

func TestNetworkClientsAreTypedAndScoped(t *testing.T) {
	provider := &networkRegionProvider{region: "us-west-2"}
	ec2fake := &fakeNetworkEC2{}
	elb := &fakeNetworkELB{}
	s3 := &fakeNetworkS3{}
	var regions []string
	d := NewDeployer(provider, types.Network{}, func(region string) (Clients, error) {
		regions = append(regions, region)
		return Clients{EC2Delete: ec2fake, ELBV2Delete: elb, S3Delete: s3}, nil
	})
	ec2client, err := d.ec2DeleteClient()
	if err != nil {
		t.Fatal(err)
	}
	exists, err := vpcExists(context.Background(), ec2client, "vpc-test")
	if err != nil || !exists || ec2fake.calls != 1 {
		t.Fatalf("exists=%v calls=%d err=%v", exists, ec2fake.calls, err)
	}
	if _, err := d.elbv2DeleteClient(); err != nil {
		t.Fatal(err)
	}
	if _, err := d.s3DeleteClient(); err != nil {
		t.Fatal(err)
	}
	if len(regions) != 1 || regions[0] != "us-west-2" {
		t.Fatalf("regions=%v", regions)
	}
	provider.region = "us-east-1"
	if _, err := d.ec2DeleteClient(); err != nil {
		t.Fatal(err)
	}
	if len(regions) != 2 || regions[1] != "us-east-1" {
		t.Fatalf("regions=%v", regions)
	}
}

func TestNetworkClientFailuresAreExplicit(t *testing.T) {
	d := NewDeployer(&networkRegionProvider{region: "us-west-2"}, types.Network{}, nil)
	if _, err := d.ec2DeleteClient(); err == nil {
		t.Fatal("missing factory accepted")
	}
	d.clientFactory = func(string) (Clients, error) { return Clients{}, nil }
	if _, err := d.ec2DeleteClient(); err == nil {
		t.Fatal("missing EC2 client accepted")
	}
	cause := errors.New("scope failed")
	d.clientSet = nil
	d.clientFactory = func(string) (Clients, error) { return Clients{}, cause }
	if _, err := d.elbv2DeleteClient(); !errors.Is(err, cause) {
		t.Fatalf("err=%v", err)
	}
}
