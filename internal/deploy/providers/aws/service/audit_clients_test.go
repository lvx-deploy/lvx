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
	"errors"
	"github.com/aws/aws-sdk-go-v2/service/autoscaling"
	"github.com/aws/aws-sdk-go-v2/service/cloudwatchlogs"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	"github.com/aws/aws-sdk-go-v2/service/elasticloadbalancingv2"
	"github.com/aws/aws-sdk-go-v2/service/iam"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"lvx-deploy/internal/types"
	"testing"
)

type fakeClients struct{ securityGroupCalls, headCalls, policyCalls int }

var _ EC2AuditAPI = (*fakeClients)(nil)
var _ ELBV2AuditAPI = (*fakeClients)(nil)
var _ IAMAuditAPI = (*fakeClients)(nil)
var _ AutoScalingAuditAPI = (*fakeClients)(nil)
var _ LogAuditAPI = (*fakeClients)(nil)
var _ S3AuditAPI = (*fakeClients)(nil)

func (f *fakeClients) DescribeSecurityGroups(_ context.Context, _ *ec2.DescribeSecurityGroupsInput, _ ...func(*ec2.Options)) (*ec2.DescribeSecurityGroupsOutput, error) {
	f.securityGroupCalls++
	return &ec2.DescribeSecurityGroupsOutput{}, nil
}
func (f *fakeClients) DescribeLaunchTemplates(_ context.Context, _ *ec2.DescribeLaunchTemplatesInput, _ ...func(*ec2.Options)) (*ec2.DescribeLaunchTemplatesOutput, error) {
	return &ec2.DescribeLaunchTemplatesOutput{}, nil
}
func (f *fakeClients) DescribeLaunchTemplateVersions(_ context.Context, _ *ec2.DescribeLaunchTemplateVersionsInput, _ ...func(*ec2.Options)) (*ec2.DescribeLaunchTemplateVersionsOutput, error) {
	return &ec2.DescribeLaunchTemplateVersionsOutput{}, nil
}
func (f *fakeClients) DescribeTargetGroups(_ context.Context, _ *elasticloadbalancingv2.DescribeTargetGroupsInput, _ ...func(*elasticloadbalancingv2.Options)) (*elasticloadbalancingv2.DescribeTargetGroupsOutput, error) {
	return &elasticloadbalancingv2.DescribeTargetGroupsOutput{}, nil
}
func (f *fakeClients) DescribeRules(_ context.Context, _ *elasticloadbalancingv2.DescribeRulesInput, _ ...func(*elasticloadbalancingv2.Options)) (*elasticloadbalancingv2.DescribeRulesOutput, error) {
	return &elasticloadbalancingv2.DescribeRulesOutput{}, nil
}
func (f *fakeClients) DescribeTags(_ context.Context, _ *elasticloadbalancingv2.DescribeTagsInput, _ ...func(*elasticloadbalancingv2.Options)) (*elasticloadbalancingv2.DescribeTagsOutput, error) {
	return &elasticloadbalancingv2.DescribeTagsOutput{}, nil
}
func (f *fakeClients) GetRole(_ context.Context, _ *iam.GetRoleInput, _ ...func(*iam.Options)) (*iam.GetRoleOutput, error) {
	return &iam.GetRoleOutput{}, nil
}
func (f *fakeClients) GetRolePolicy(_ context.Context, _ *iam.GetRolePolicyInput, _ ...func(*iam.Options)) (*iam.GetRolePolicyOutput, error) {
	return &iam.GetRolePolicyOutput{}, nil
}
func (f *fakeClients) DescribeAutoScalingGroups(_ context.Context, _ *autoscaling.DescribeAutoScalingGroupsInput, _ ...func(*autoscaling.Options)) (*autoscaling.DescribeAutoScalingGroupsOutput, error) {
	return &autoscaling.DescribeAutoScalingGroupsOutput{}, nil
}

func (f *fakeClients) DescribePolicies(context.Context, *autoscaling.DescribePoliciesInput, ...func(*autoscaling.Options)) (*autoscaling.DescribePoliciesOutput, error) {
	f.policyCalls++
	return &autoscaling.DescribePoliciesOutput{}, nil
}
func (*fakeClients) DescribeLogGroups(context.Context, *cloudwatchlogs.DescribeLogGroupsInput, ...func(*cloudwatchlogs.Options)) (*cloudwatchlogs.DescribeLogGroupsOutput, error) {
	return &cloudwatchlogs.DescribeLogGroupsOutput{}, nil
}
func (f *fakeClients) HeadObject(context.Context, *s3.HeadObjectInput, ...func(*s3.Options)) (*s3.HeadObjectOutput, error) {
	f.headCalls++
	return &s3.HeadObjectOutput{}, nil
}

func TestClientsUseTypedDependenciesAndRegion(t *testing.T) {
	fake := &fakeClients{}
	var regions []string
	factory := func(region string) (Clients, error) {
		regions = append(regions, region)
		return Clients{EC2: fake, ELBV2: fake, IAM: fake, AutoScaling: fake, Logs: fake, S3: fake}, nil
	}
	d := NewDeployer(fakeProvider{}, types.Service{ID: "srv-test"}, factory)
	d.state.Region = "us-west-2"
	if err := d.discoverServiceEC2Resources(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, err := d.clientsForRegion(); err != nil {
		t.Fatal(err)
	}
	if fake.securityGroupCalls != 1 || len(regions) != 1 || regions[0] != "us-west-2" {
		t.Fatalf("calls=%d regions=%v", fake.securityGroupCalls, regions)
	}
	d.state.Region = "us-east-1"
	if _, err := d.clientsForRegion(); err != nil {
		t.Fatal(err)
	}
	if len(regions) != 2 || regions[1] != "us-east-1" {
		t.Fatalf("regions=%v", regions)
	}
}

func TestClientsMissingAndFactoryFailure(t *testing.T) {
	d := NewDeployer(fakeProvider{}, types.Service{}, nil)
	if _, err := d.clientsForRegion(); err == nil {
		t.Fatal("missing factory accepted")
	}
	d.clientFactory = func(string) (Clients, error) { return Clients{}, nil }
	if _, err := d.clientsForRegion(); err == nil {
		t.Fatal("incomplete clients accepted")
	}
	cause := errors.New("scope failure")
	d.clientFactory = func(string) (Clients, error) { return Clients{}, cause }
	if _, err := d.clientsForRegion(); !errors.Is(err, cause) {
		t.Fatalf("err=%v", err)
	}
}

func TestSupportingAuditReadsUseInjectedClients(t *testing.T) {
	fake := &fakeClients{}
	factory := func(string) (Clients, error) {
		return Clients{EC2: fake, ELBV2: fake, IAM: fake, AutoScaling: fake, Logs: fake, S3: fake}, nil
	}
	d := NewDeployer(fakeProvider{}, types.Service{ID: "srv-test"}, factory)
	d.state.Region = "us-west-2"
	d.state.AutoScalingGroupName = "asg-test"
	if err := d.discoverServiceASGScalingPolicy(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := d.reconcileServiceAuthManifest(context.Background()); err != nil {
		t.Fatal(err)
	}
	if fake.policyCalls != 1 || fake.headCalls != 1 || !d.state.ASGScalingPolicyTargetKnown || !d.state.AuthManifestPresent {
		t.Fatalf("fake=%+v state=%+v", fake, d.state)
	}
}
