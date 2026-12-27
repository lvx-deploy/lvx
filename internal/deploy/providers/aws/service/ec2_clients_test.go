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

package service

import (
	"context"
	"lvx-deploy/internal/types"
	"reflect"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	ec2types "github.com/aws/aws-sdk-go-v2/service/ec2/types"
)

type fakeEC2Mutation struct {
	EC2MutationAPI
	calls []string
	ami   string
}

func (f *fakeEC2Mutation) CreateSecurityGroup(context.Context, *ec2.CreateSecurityGroupInput, ...func(*ec2.Options)) (*ec2.CreateSecurityGroupOutput, error) {
	f.calls = append(f.calls, "create-sg")
	return &ec2.CreateSecurityGroupOutput{GroupId: aws.String("sg-test")}, nil
}
func (f *fakeEC2Mutation) AuthorizeSecurityGroupIngress(context.Context, *ec2.AuthorizeSecurityGroupIngressInput, ...func(*ec2.Options)) (*ec2.AuthorizeSecurityGroupIngressOutput, error) {
	f.calls = append(f.calls, "ingress")
	return &ec2.AuthorizeSecurityGroupIngressOutput{}, nil
}
func (f *fakeEC2Mutation) AuthorizeSecurityGroupEgress(context.Context, *ec2.AuthorizeSecurityGroupEgressInput, ...func(*ec2.Options)) (*ec2.AuthorizeSecurityGroupEgressOutput, error) {
	f.calls = append(f.calls, "egress")
	return &ec2.AuthorizeSecurityGroupEgressOutput{}, nil
}
func (f *fakeEC2Mutation) DescribeLaunchTemplates(context.Context, *ec2.DescribeLaunchTemplatesInput, ...func(*ec2.Options)) (*ec2.DescribeLaunchTemplatesOutput, error) {
	f.calls = append(f.calls, "describe-lt")
	return &ec2.DescribeLaunchTemplatesOutput{}, nil
}
func (f *fakeEC2Mutation) CreateLaunchTemplate(_ context.Context, in *ec2.CreateLaunchTemplateInput, _ ...func(*ec2.Options)) (*ec2.CreateLaunchTemplateOutput, error) {
	f.calls = append(f.calls, "create-lt")
	f.ami = aws.ToString(in.LaunchTemplateData.ImageId)
	return &ec2.CreateLaunchTemplateOutput{LaunchTemplate: &ec2types.LaunchTemplate{LaunchTemplateId: aws.String("lt-test")}}, nil
}
func (f *fakeEC2Mutation) DeleteLaunchTemplate(context.Context, *ec2.DeleteLaunchTemplateInput, ...func(*ec2.Options)) (*ec2.DeleteLaunchTemplateOutput, error) {
	f.calls = append(f.calls, "delete-lt")
	return &ec2.DeleteLaunchTemplateOutput{}, nil
}
func (f *fakeEC2Mutation) DeleteSecurityGroup(context.Context, *ec2.DeleteSecurityGroupInput, ...func(*ec2.Options)) (*ec2.DeleteSecurityGroupOutput, error) {
	f.calls = append(f.calls, "delete-sg")
	return &ec2.DeleteSecurityGroupOutput{}, nil
}

func TestEC2MutationsUseInjectedClient(t *testing.T) {
	fake := &fakeEC2Mutation{}
	audit := &fakeClients{}
	factory := func(string) (Clients, error) {
		return Clients{EC2: audit, EC2Mutation: fake, ELBV2: audit, IAM: audit, AutoScaling: audit, Logs: audit, S3: audit}, nil
	}
	d := NewDeployer(fakeProvider{}, types.Service{ID: "srv-test", BoundImage: types.BoundImageSnapshot{AMIID: "ami-test", InstanceType: "g5.xlarge"}}, factory)
	d.state.Region = "us-west-2"
	d.state.VpcID = "vpc-test"
	d.state.ALBSecurityGroupID = "sg-alb"
	if err := d.createServiceSecurityGroup(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := d.createLaunchTemplate(context.Background()); err != nil {
		t.Fatal(err)
	}
	if fake.ami != "ami-test" {
		t.Fatalf("AMI=%q", fake.ami)
	}
	if d.state.LaunchTemplateID != "lt-test" || d.state.SecurityGroupID != "sg-test" {
		t.Fatalf("state=%+v", d.state)
	}
	if err := d.deleteLaunchTemplate(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := d.deleteServiceSecurityGroup(context.Background()); err != nil {
		t.Fatal(err)
	}
	want := []string{"create-sg", "ingress", "egress", "describe-lt", "create-lt", "delete-lt", "delete-sg"}
	if !reflect.DeepEqual(fake.calls, want) {
		t.Fatalf("calls=%v want=%v", fake.calls, want)
	}
}
