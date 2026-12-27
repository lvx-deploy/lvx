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
	"fmt"
	"strings"
	"time"

	"lvx-deploy/internal/ec2quota"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/autoscaling"
	asgtypes "github.com/aws/aws-sdk-go-v2/service/autoscaling/types"
)

const (
	instancePollInterval = 15 * time.Second
	instancePollTimeout  = 5 * time.Minute
)

// waitForInstance polls the Auto Scaling Group until the deploy-owned capacity is
// in the InService lifecycle state. Fixed-size services wait for desired capacity;
// elastic services wait for their configured minimum because target tracking owns
// desired capacity after deploy.
//
// The step is expected to complete quickly (typically within 1-2 minutes). A 5-minute
// timeout is applied to surface stuck deployments early.
func (d *Deployer) waitForInstance(ctx context.Context) error {
	if d.state.AutoScalingGroupName == "" {
		return fmt.Errorf("auto scaling group name is not set; ensure the ASG create step ran first")
	}

	asgClient, err := d.asgClient()
	if err != nil {
		return err
	}
	required := d.bootstrapRequiredCapacity()
	if required <= 0 {
		return fmt.Errorf("cannot wait for service instances with required startup capacity %d", required)
	}
	exact := d.bootstrapRequiresExactPopulation()

	deadline := time.Now().Add(instancePollTimeout)

	for {
		inService, desired, total, err := countInServiceInstances(ctx, asgClient, d.state.AutoScalingGroupName)
		if err != nil {
			return fmt.Errorf("failed to describe auto scaling group while waiting for instance: %w", err)
		}
		if bootstrapPopulationReady(inService, total, required, exact) {
			return nil
		}

		if time.Now().After(deadline) {
			activityMsg, activityErr := latestFailedScalingActivity(ctx, asgClient, d.state.AutoScalingGroupName)
			if activityErr != nil {
				return fmt.Errorf("timed out waiting for %d EC2 instances to become InService in ASG %s (desired=%d total=%d in_service=%d); additionally failed to load scaling activity diagnostics: %w",
					required,
					d.state.AutoScalingGroupName,
					desired,
					total,
					inService,
					activityErr,
				)
			}

			if activityMsg != "" {
				if ec2quota.IsVcpuLimitExceeded(errors.New(activityMsg)) {
					return ec2quota.ServiceLaunchFailureError(d.service.ID, d.serviceRegion(), d.serviceInstanceType())
				}
				return fmt.Errorf("timed out waiting for %d EC2 instances to become InService in ASG %s (desired=%d total=%d in_service=%d). Latest failed scaling activity: %s",
					required,
					d.state.AutoScalingGroupName,
					desired,
					total,
					inService,
					activityMsg,
				)
			}

			return fmt.Errorf("timed out waiting for %d EC2 instances to become InService in ASG %s (desired=%d total=%d in_service=%d)",
				required,
				d.state.AutoScalingGroupName,
				desired,
				total,
				inService,
			)
		}

		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(instancePollInterval):
		}
	}
}

// countInServiceInstances returns the number of instances with lifecycle state InService
// in the named Auto Scaling Group.
func countInServiceInstances(ctx context.Context, asgClient asgDescribeAPI, groupName string) (inService int, desired int32, total int, err error) {
	out, err := asgClient.DescribeAutoScalingGroups(ctx, &autoscaling.DescribeAutoScalingGroupsInput{
		AutoScalingGroupNames: []string{groupName},
	})
	if err != nil {
		return 0, 0, 0, err
	}
	if len(out.AutoScalingGroups) == 0 {
		return 0, 0, 0, fmt.Errorf("auto scaling group %q not found", groupName)
	}

	group := out.AutoScalingGroups[0]
	desired = aws.ToInt32(group.DesiredCapacity)
	total = len(group.Instances)

	count := 0
	for _, inst := range group.Instances {
		if inst.LifecycleState == asgtypes.LifecycleStateInService {
			count++
		}
	}

	return count, desired, total, nil
}

type asgActivityAPI interface {
	DescribeScalingActivities(context.Context, *autoscaling.DescribeScalingActivitiesInput, ...func(*autoscaling.Options)) (*autoscaling.DescribeScalingActivitiesOutput, error)
}

func latestFailedScalingActivity(ctx context.Context, asgClient asgActivityAPI, groupName string) (string, error) {
	out, err := asgClient.DescribeScalingActivities(ctx, &autoscaling.DescribeScalingActivitiesInput{
		AutoScalingGroupName: aws.String(groupName),
		MaxRecords:           aws.Int32(20),
	})
	if err != nil {
		return "", err
	}

	for _, act := range out.Activities {
		status := strings.ToLower(string(act.StatusCode))
		if status != "failed" && status != "cancelled" {
			continue
		}

		parts := make([]string, 0, 4)
		if v := aws.ToString(act.Description); v != "" {
			parts = append(parts, "description="+v)
		}
		if v := aws.ToString(act.Cause); v != "" {
			parts = append(parts, "cause="+v)
		}
		if v := aws.ToString(act.Details); v != "" {
			parts = append(parts, "details="+v)
		}
		if v := aws.ToString(act.StatusMessage); v != "" {
			parts = append(parts, "status_message="+v)
		}

		if len(parts) == 0 {
			return fmt.Sprintf("status=%s", act.StatusCode), nil
		}

		return strings.Join(parts, " | "), nil
	}

	return "", nil
}
