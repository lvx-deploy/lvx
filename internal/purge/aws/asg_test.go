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
	"context"
	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/autoscaling"
	asgtypes "github.com/aws/aws-sdk-go-v2/service/autoscaling/types"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	ec2types "github.com/aws/aws-sdk-go-v2/service/ec2/types"
	purgecore "lvx-deploy/internal/purge"
	"testing"
)

type asgFake struct {
	project, account string
	deleted          bool
	instance         string
}

type instanceNetworkFake struct{ networkFake }

func (f *instanceNetworkFake) DescribeTags(ctx context.Context, in *ec2.DescribeTagsInput, opts ...func(*ec2.Options)) (*ec2.DescribeTagsOutput, error) {
	out, err := f.networkFake.DescribeTags(ctx, in, opts...)
	if err == nil {
		out.Tags = append(out.Tags, ec2types.TagDescription{ResourceId: aws.String(in.Filters[0].Values[0]), Key: aws.String("lvx-deploy:component"), Value: aws.String("service")})
	}
	return out, err
}

func (f *asgFake) DescribeAutoScalingGroups(_ context.Context, in *autoscaling.DescribeAutoScalingGroupsInput, _ ...func(*autoscaling.Options)) (*autoscaling.DescribeAutoScalingGroupsOutput, error) {
	name := in.AutoScalingGroupNames[0]
	group := asgtypes.AutoScalingGroup{AutoScalingGroupName: aws.String(name), AutoScalingGroupARN: aws.String("arn:aws:autoscaling:us-west-2:" + f.account + ":autoScalingGroup:uuid:autoScalingGroupName/" + name), Tags: []asgtypes.TagDescription{{Key: aws.String("lvx-deploy:managed"), Value: aws.String("true")}, {Key: aws.String("lvx-deploy:project_id"), Value: aws.String(f.project)}}}
	if f.instance != "" {
		group.Instances = []asgtypes.Instance{{InstanceId: aws.String(f.instance)}}
	}
	return &autoscaling.DescribeAutoScalingGroupsOutput{AutoScalingGroups: []asgtypes.AutoScalingGroup{group}}, nil
}
func (f *asgFake) DeleteAutoScalingGroup(_ context.Context, in *autoscaling.DeleteAutoScalingGroupInput, _ ...func(*autoscaling.Options)) (*autoscaling.DeleteAutoScalingGroupOutput, error) {
	if !aws.ToBool(in.ForceDelete) {
		panic("expected group termination")
	}
	f.deleted = true
	return &autoscaling.DeleteAutoScalingGroupOutput{}, nil
}
func TestDeleteProjectASGVerifiesAndSignalsPending(t *testing.T) {
	scope := purgecore.Scope{AccountID: "123456789012", Region: "us-west-2", ProjectID: "prj-test1234"}
	name := "lvx-prj-test1234-srv-abcd1234"
	f := &asgFake{project: "prj-other123", account: scope.AccountID}
	approved := map[string]struct{}{name: {}}
	network := &instanceNetworkFake{}
	instances := map[string]string{}
	if _, err := DeleteProjectASG(context.Background(), f, network, scope, name, approved, instances); err == nil || f.deleted {
		t.Fatal("expected wrong project refusal")
	}
	f.project = scope.ProjectID
	f.account = "999999999999"
	if _, err := DeleteProjectASG(context.Background(), f, network, scope, name, approved, instances); err == nil || f.deleted {
		t.Fatal("expected wrong account refusal")
	}
	f.account = scope.AccountID
	f.instance = "i-new"
	if _, err := DeleteProjectASG(context.Background(), f, network, scope, name, approved, instances); err == nil || f.deleted {
		t.Fatal("expected unreviewed instance refusal")
	}
	approved["i-new"] = struct{}{}
	instances["i-new"] = "service_instance"
	network.foreign = "i-new"
	if _, err := DeleteProjectASG(context.Background(), f, network, scope, name, approved, instances); err == nil || f.deleted {
		t.Fatal("expected changed instance ownership refusal")
	}
	network.foreign = ""
	pending, err := DeleteProjectASG(context.Background(), f, network, scope, name, approved, instances)
	if err != nil || !pending || !f.deleted {
		t.Fatalf("expected pending deletion: %v", err)
	}
}
