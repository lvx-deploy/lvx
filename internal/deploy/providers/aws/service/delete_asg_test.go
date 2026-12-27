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
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/autoscaling"
	asgtypes "github.com/aws/aws-sdk-go-v2/service/autoscaling/types"
)

type fakeASGDescribe struct {
	groups []asgtypes.AutoScalingGroup
	err    error
}

func (f *fakeASGDescribe) DescribeAutoScalingGroups(context.Context, *autoscaling.DescribeAutoScalingGroupsInput, ...func(*autoscaling.Options)) (*autoscaling.DescribeAutoScalingGroupsOutput, error) {
	if f.err != nil {
		return nil, f.err
	}
	return &autoscaling.DescribeAutoScalingGroupsOutput{AutoScalingGroups: f.groups}, nil
}

func TestDescribeASGDeletion_GoneWhenEmpty(t *testing.T) {
	snap, err := DescribeASGDeletion(context.Background(), &fakeASGDescribe{}, "lvx-srv-x")
	if err != nil {
		t.Fatal(err)
	}
	if !snap.Gone {
		t.Fatal("expected Gone when describe returns no groups")
	}
}

func TestDescribeASGDeletion_EmptyName(t *testing.T) {
	snap, err := DescribeASGDeletion(context.Background(), &fakeASGDescribe{}, "")
	if err != nil {
		t.Fatal(err)
	}
	if !snap.Gone || snap.Summary != "no ASG" {
		t.Fatalf("got %+v", snap)
	}
}

func TestDescribeASGDeletion_InstancesTerminating(t *testing.T) {
	fake := &fakeASGDescribe{
		groups: []asgtypes.AutoScalingGroup{{
			AutoScalingGroupName: aws.String("lvx-srv-x"),
			Instances:            []asgtypes.Instance{{}, {}},
		}},
	}
	snap, err := DescribeASGDeletion(context.Background(), fake, "lvx-srv-x")
	if err != nil {
		t.Fatal(err)
	}
	if snap.Gone || snap.InstanceCount != 2 {
		t.Fatalf("got %+v", snap)
	}
	if snap.Summary != "2 instance(s) terminating" {
		t.Fatalf("summary=%q", snap.Summary)
	}
}
