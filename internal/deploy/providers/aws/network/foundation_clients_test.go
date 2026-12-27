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
	"reflect"
	"testing"
)

type fakeFoundationEC2 struct {
	EC2FoundationAPI
	calls []string
}

func (f *fakeFoundationEC2) DescribeVpcs(context.Context, *ec2.DescribeVpcsInput, ...func(*ec2.Options)) (*ec2.DescribeVpcsOutput, error) {
	f.calls = append(f.calls, "describe-vpc")
	return &ec2.DescribeVpcsOutput{Vpcs: []ec2types.Vpc{{VpcId: aws.String("vpc-test")}}}, nil
}
func (f *fakeFoundationEC2) CreateTags(context.Context, *ec2.CreateTagsInput, ...func(*ec2.Options)) (*ec2.CreateTagsOutput, error) {
	f.calls = append(f.calls, "tag-vpc")
	return &ec2.CreateTagsOutput{}, nil
}
func (f *fakeFoundationEC2) ModifyVpcAttribute(context.Context, *ec2.ModifyVpcAttributeInput, ...func(*ec2.Options)) (*ec2.ModifyVpcAttributeOutput, error) {
	f.calls = append(f.calls, "enable-dns")
	return &ec2.ModifyVpcAttributeOutput{}, nil
}

func TestExistingFoundationUsesInjectedEC2(t *testing.T) {
	fake := &fakeFoundationEC2{}
	provider := &networkRegionProvider{region: "us-west-2"}
	d := NewDeployer(provider, types.Network{}, func(region string) (Clients, error) {
		if region != "us-west-2" {
			t.Fatalf("region=%q", region)
		}
		return Clients{EC2Foundation: fake}, nil
	})
	d.state.VPCId = "vpc-test"
	if err := d.createVPC(context.Background()); err != nil {
		t.Fatal(err)
	}
	if want := []string{"describe-vpc", "tag-vpc", "enable-dns", "enable-dns"}; !reflect.DeepEqual(fake.calls, want) {
		t.Fatalf("calls=%v want=%v", fake.calls, want)
	}
}
