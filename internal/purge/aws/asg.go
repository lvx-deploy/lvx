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
	"fmt"
	sdk "github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/aws/arn"
	"github.com/aws/aws-sdk-go-v2/service/autoscaling"
	awstags "lvx-deploy/internal/deploy/providers/aws/tags"
	purgecore "lvx-deploy/internal/purge"
	"strings"
)

type AutoScalingAPI interface {
	DescribeAutoScalingGroups(context.Context, *autoscaling.DescribeAutoScalingGroupsInput, ...func(*autoscaling.Options)) (*autoscaling.DescribeAutoScalingGroupsOutput, error)
	DeleteAutoScalingGroup(context.Context, *autoscaling.DeleteAutoScalingGroupInput, ...func(*autoscaling.Options)) (*autoscaling.DeleteAutoScalingGroupOutput, error)
}

// DeleteProjectASG terminates the group's instances as part of its explicitly
// reviewed deletion. The caller must disclose this effect before confirmation.
func DeleteProjectASG(ctx context.Context, c AutoScalingAPI, network NetworkAPI, scope purgecore.Scope, name string, approved map[string]struct{}, approvedInstances map[string]string) (bool, error) {
	if c == nil || network == nil || scope.AccountID == "" || scope.Region == "" || scope.ProjectID == "" || !strings.HasPrefix(name, "lvx-"+scope.ProjectID+"-") {
		return false, fmt.Errorf("auto scaling group is outside the reviewed project scope")
	}
	if _, ok := approved[name]; !ok {
		return false, fmt.Errorf("auto scaling group was not included in the reviewed plan")
	}
	out, err := c.DescribeAutoScalingGroups(ctx, &autoscaling.DescribeAutoScalingGroupsInput{AutoScalingGroupNames: []string{name}})
	if err != nil {
		return false, fmt.Errorf("describe project auto scaling group: %w", err)
	}
	if out == nil {
		return false, fmt.Errorf("cannot verify auto scaling group")
	}
	if len(out.AutoScalingGroups) == 0 {
		return false, nil
	}
	if len(out.AutoScalingGroups) != 1 {
		return false, fmt.Errorf("unexpected auto scaling group result")
	}
	group := out.AutoScalingGroups[0]
	parsed, err := arn.Parse(sdk.ToString(group.AutoScalingGroupARN))
	if err != nil || parsed.Service != "autoscaling" || parsed.Region != scope.Region || parsed.AccountID != scope.AccountID || sdk.ToString(group.AutoScalingGroupName) != name || !strings.HasSuffix(parsed.Resource, ":autoScalingGroupName/"+name) {
		return false, fmt.Errorf("auto scaling group does not match the reviewed AWS scope")
	}
	tags := map[string]string{}
	for _, tag := range group.Tags {
		tags[sdk.ToString(tag.Key)] = sdk.ToString(tag.Value)
	}
	if !awstags.BelongsToDeployProject(tags, scope.ProjectID) {
		return false, fmt.Errorf("auto scaling group is not tagged as managed by this project")
	}
	for _, instance := range group.Instances {
		id := sdk.ToString(instance.InstanceId)
		if id == "" {
			return false, fmt.Errorf("auto scaling group has an instance without an ID")
		}
		if _, ok := approved[id]; !ok {
			return false, fmt.Errorf("auto scaling group instance %s was not included in the reviewed plan", id)
		}
		kind, ok := approvedInstances[id]
		if !ok || (kind != "service_instance" && kind != "ephemeral_instance") {
			return false, fmt.Errorf("auto scaling group instance %s has no reviewed instance classification", id)
		}
		if err := verifyEC2Tags(ctx, network, scope.ProjectID, id, kind); err != nil {
			return false, err
		}
	}
	_, err = c.DeleteAutoScalingGroup(ctx, &autoscaling.DeleteAutoScalingGroupInput{AutoScalingGroupName: sdk.String(name), ForceDelete: sdk.Bool(true)})
	if err != nil {
		return false, fmt.Errorf("delete project auto scaling group: %w", err)
	}
	return true, nil
}
