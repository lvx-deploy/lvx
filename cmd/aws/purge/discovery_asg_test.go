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

package purge

import (
	"context"
	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/autoscaling"
	types "github.com/aws/aws-sdk-go-v2/service/autoscaling/types"
	"testing"
)

type asgDiscoveryFake struct{}

func (asgDiscoveryFake) DescribeAutoScalingGroups(_ context.Context, in *autoscaling.DescribeAutoScalingGroupsInput, _ ...func(*autoscaling.Options)) (*autoscaling.DescribeAutoScalingGroupsOutput, error) {

	if in.NextToken == nil {
		return &autoscaling.DescribeAutoScalingGroupsOutput{NextToken: aws.String("next")}, nil
	}
	return &autoscaling.DescribeAutoScalingGroupsOutput{AutoScalingGroups: []types.AutoScalingGroup{{AutoScalingGroupName: aws.String("group"), Tags: []types.TagDescription{{Key: aws.String("lvx-deploy:managed"), Value: aws.String("true")}, {Key: aws.String("lvx-deploy:project_id"), Value: aws.String("prj-test1234")}}}}}, nil
}
func TestASGCandidatesPaginates(t *testing.T) {
	got, err := asgCandidates(context.Background(), "prj-test1234", asgDiscoveryFake{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := got["auto_scaling_group\tgroup"]; !ok {
		t.Fatalf("missing group: %v", got)
	}
}
