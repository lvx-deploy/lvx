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
	"fmt"
	sdk "github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/autoscaling"
	asgtypes "github.com/aws/aws-sdk-go-v2/service/autoscaling/types"
	awstags "lvx-deploy/internal/deploy/providers/aws/tags"
)

type asgReader interface {
	DescribeAutoScalingGroups(context.Context, *autoscaling.DescribeAutoScalingGroupsInput, ...func(*autoscaling.Options)) (*autoscaling.DescribeAutoScalingGroupsOutput, error)
}

func asgCandidates(ctx context.Context, projectID string, c asgReader, ec2Resources map[string]struct{}) (map[string]struct{}, error) {
	found := map[string]struct{}{}
	prefix := awstags.Prefix

	var token *string
	for {
		out, err := c.DescribeAutoScalingGroups(ctx, &autoscaling.DescribeAutoScalingGroupsInput{NextToken: token, Filters: []asgtypes.Filter{{Name: sdk.String("tag:" + prefix + "managed"), Values: []string{"true"}}, {Name: sdk.String("tag:" + prefix + "project_id"), Values: []string{projectID}}}})
		if err != nil {
			return nil, fmt.Errorf("list project auto scaling groups: %w", err)
		}
		if out == nil {
			return nil, fmt.Errorf("empty auto scaling group listing")
		}
		for _, group := range out.AutoScalingGroups {
			tags := map[string]string{}
			for _, tag := range group.Tags {
				tags[sdk.ToString(tag.Key)] = sdk.ToString(tag.Value)
			}
			name := sdk.ToString(group.AutoScalingGroupName)
			if name != "" && awstags.BelongsToDeployProject(tags, projectID) {
				found["auto_scaling_group\t"+name] = struct{}{}
				for _, instance := range group.Instances {
					id := sdk.ToString(instance.InstanceId)
					if id == "" {
						return nil, fmt.Errorf("auto scaling group has an instance without an ID")
					}
					_, service := ec2Resources["service_instance\t"+id]
					_, ephemeral := ec2Resources["ephemeral_instance\t"+id]
					if !service && !ephemeral {
						found["unclassified_asg_instance\t"+id] = struct{}{}
					}
				}
			}
		}
		if out.NextToken == nil || sdk.ToString(out.NextToken) == "" {
			break
		}
		if sdk.ToString(out.NextToken) == sdk.ToString(token) {
			return nil, fmt.Errorf("invalid auto scaling pagination")
		}
		token = out.NextToken
	}

	return found, nil
}
