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
	"fmt"
	"strings"
	"time"

	"lvx-deploy/internal/awsapierr"
	"lvx-deploy/internal/defaults"
	"lvx-deploy/internal/deploy/deployment"
	awstags "lvx-deploy/internal/deploy/providers/aws/tags"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/autoscaling"
	asgtypes "github.com/aws/aws-sdk-go-v2/service/autoscaling/types"
)

// asgHealthCheckGracePeriod is how long the ASG ignores ELB health checks after
// an instance launches. A launch image can still incur slow first-read hydration
// of snapshot-backed model blocks before vLLM compiles kernels and /health passes,
// so the grace period matches LVX's 85-minute service bootstrap watch budget.
const asgHealthCheckGracePeriod = int32(deployment.ServiceBootstrapTimeout / time.Second)

// asgMutateAPI is the Auto Scaling surface used to create or update a service ASG.
type asgMutateAPI interface {
	CreateAutoScalingGroup(ctx context.Context, params *autoscaling.CreateAutoScalingGroupInput, optFns ...func(*autoscaling.Options)) (*autoscaling.CreateAutoScalingGroupOutput, error)
	UpdateAutoScalingGroup(ctx context.Context, params *autoscaling.UpdateAutoScalingGroupInput, optFns ...func(*autoscaling.Options)) (*autoscaling.UpdateAutoScalingGroupOutput, error)
}

// asgName returns the canonical Auto Scaling Group name for the service.
func asgName(projectID, serviceID string) string {
	return defaults.ServiceAWSResourceName(projectID, serviceID)
}

// createAutoScalingGroup creates or reconciles an ASG referencing the service's Launch Template.
//
// The ASG is placed in the private subnets of the network VPC with the service
// target group attached so instances register automatically. Desired / min / max
// capacity comes from the service scaling plan (defaulting to 1 / 1 / 1 when unset).
//
// If the ASG already exists, capacity and launch-template pointers are updated via
// UpdateAutoScalingGroup so scaling edits apply on service UPDATE.
func (d *Deployer) createAutoScalingGroup(ctx context.Context) error {
	if d.state.LaunchTemplateID == "" {
		return fmt.Errorf("launch template ID is not set; ensure the LT create step ran first")
	}
	if d.state.TargetGroupARN == "" {
		return fmt.Errorf("target group ARN is not set; ensure the TG create step ran first")
	}

	asgClient, err := d.asgClient()
	if err != nil {
		return err
	}

	name := asgName(d.provider.ProjectID(), d.service.ID)
	capPlan := d.scalingCapacityPlan()
	minSize, maxSize, desired := capPlan.Min, capPlan.Max, capPlan.Desired

	tagMap := awstags.WithName(d.lvxTagMap("auto_scaling_group", nil), name)
	asgTags := make([]asgtypes.Tag, 0, len(tagMap))
	for k, v := range tagMap {
		k, v := k, v
		asgTags = append(asgTags, asgtypes.Tag{
			Key:               aws.String(k),
			Value:             aws.String(v),
			ResourceId:        aws.String(name),
			ResourceType:      aws.String("auto-scaling-group"),
			PropagateAtLaunch: aws.Bool(true),
		})
	}

	vpcZoneIDs := d.state.SubnetIDs

	const maxCreateAttempts = 6
	for attempt := 1; attempt <= maxCreateAttempts; attempt++ {
		_, err = asgClient.CreateAutoScalingGroup(ctx, &autoscaling.CreateAutoScalingGroupInput{
			AutoScalingGroupName: aws.String(name),
			LaunchTemplate: &asgtypes.LaunchTemplateSpecification{
				LaunchTemplateId: aws.String(d.state.LaunchTemplateID),
				Version:          aws.String("$Latest"),
			},
			TargetGroupARNs:        []string{d.state.TargetGroupARN},
			VPCZoneIdentifier:      aws.String(strings.Join(vpcZoneIDs, ",")),
			MinSize:                aws.Int32(minSize),
			MaxSize:                aws.Int32(maxSize),
			DesiredCapacity:        aws.Int32(desired),
			HealthCheckType:        aws.String("ELB"),
			HealthCheckGracePeriod: aws.Int32(asgHealthCheckGracePeriod),
			Tags:                   asgTags,
		})
		if err == nil {
			d.state.AutoScalingGroupName = name
			return nil
		}

		if awsapierr.HasCode(err, "AlreadyExists") {
			d.state.AutoScalingGroupName = name
			return d.updateExistingAutoScalingGroup(ctx, asgClient, name, capPlan)
		}

		if !isInstanceProfilePropagationError(err) || attempt == maxCreateAttempts {
			return fmt.Errorf("failed to create auto scaling group: %w", err)
		}

		// Retry only profile propagation failures; IAM can take time to become visible to EC2/ASG.
		backoff := time.Duration(attempt*attempt) * time.Second
		if backoff > 15*time.Second {
			backoff = 15 * time.Second
		}

		select {
		case <-ctx.Done():
			return fmt.Errorf("failed to create auto scaling group: %w", ctx.Err())
		case <-time.After(backoff):
		}
	}

	return fmt.Errorf("failed to create auto scaling group: exhausted retries")
}

// updateExistingAutoScalingGroup reconciles capacity and launch template on an existing ASG.
func (d *Deployer) updateExistingAutoScalingGroup(ctx context.Context, asgClient asgMutateAPI, name string, capPlan scalingCapacityPlan) error {
	input := &autoscaling.UpdateAutoScalingGroupInput{
		AutoScalingGroupName: aws.String(name),
		LaunchTemplate: &asgtypes.LaunchTemplateSpecification{
			LaunchTemplateId: aws.String(d.state.LaunchTemplateID),
			Version:          aws.String("$Latest"),
		},
		MinSize:                aws.Int32(capPlan.Min),
		MaxSize:                aws.Int32(capPlan.Max),
		HealthCheckType:        aws.String("ELB"),
		HealthCheckGracePeriod: aws.Int32(asgHealthCheckGracePeriod),
	}
	if capPlan.SetDesiredOnUpdate {
		input.DesiredCapacity = aws.Int32(capPlan.Desired)
	}
	_, err := asgClient.UpdateAutoScalingGroup(ctx, input)
	if err != nil {
		return fmt.Errorf("failed to update auto scaling group %q: %w", name, err)
	}
	if d.state.TargetGroupARN != "" {
		if asgFull, fullErr := d.asgClient(); fullErr == nil {
			_, _ = asgFull.AttachLoadBalancerTargetGroups(ctx, &autoscaling.AttachLoadBalancerTargetGroupsInput{
				AutoScalingGroupName: aws.String(name),
				TargetGroupARNs:      []string{d.state.TargetGroupARN},
			})
		}
	}
	return nil
}
