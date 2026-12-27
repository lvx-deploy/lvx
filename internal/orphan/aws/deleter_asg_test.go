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
	"errors"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/autoscaling"
	asgtypes "github.com/aws/aws-sdk-go-v2/service/autoscaling/types"
)

type fakeASGDeleteClient struct {
	deleteCalls   int
	describeCalls int
	deleteErr     error
	describeOut   *autoscaling.DescribeAutoScalingGroupsOutput
	describeErr   error
}

func (f *fakeASGDeleteClient) DeleteAutoScalingGroup(ctx context.Context, params *autoscaling.DeleteAutoScalingGroupInput, optFns ...func(*autoscaling.Options)) (*autoscaling.DeleteAutoScalingGroupOutput, error) {
	f.deleteCalls++
	if f.deleteErr != nil {
		return nil, f.deleteErr
	}
	return &autoscaling.DeleteAutoScalingGroupOutput{}, nil
}

func (f *fakeASGDeleteClient) DescribeAutoScalingGroups(ctx context.Context, params *autoscaling.DescribeAutoScalingGroupsInput, optFns ...func(*autoscaling.Options)) (*autoscaling.DescribeAutoScalingGroupsOutput, error) {
	f.describeCalls++
	if f.describeErr != nil {
		return nil, f.describeErr
	}
	if f.describeOut != nil {
		return f.describeOut, nil
	}
	return &autoscaling.DescribeAutoScalingGroupsOutput{}, nil
}

func TestDeleteAutoScalingGroup_FireAndForgetPending(t *testing.T) {
	fake := &fakeASGDeleteClient{
		describeOut: &autoscaling.DescribeAutoScalingGroupsOutput{
			AutoScalingGroups: []asgtypes.AutoScalingGroup{
				{AutoScalingGroupName: aws.String("lvx-srv-1")},
			},
		},
	}
	d := &Deleter{asg: fake}
	err := d.deleteAutoScalingGroup(context.Background(), "lvx-srv-1")
	var pending *pendingDeletionError
	if !errors.As(err, &pending) {
		t.Fatalf("expected pendingDeletionError, got %v", err)
	}
	if fake.deleteCalls != 1 || fake.describeCalls != 1 {
		t.Fatalf("deleteCalls=%d describeCalls=%d want 1/1 (no polling)", fake.deleteCalls, fake.describeCalls)
	}
}

func TestDeleteAutoScalingGroup_AlreadyGoneAfterDelete(t *testing.T) {
	fake := &fakeASGDeleteClient{
		describeOut: &autoscaling.DescribeAutoScalingGroupsOutput{},
	}
	d := &Deleter{asg: fake}
	if err := d.deleteAutoScalingGroup(context.Background(), "lvx-srv-1"); err != nil {
		t.Fatalf("expected nil when ASG already gone, got %v", err)
	}
}
