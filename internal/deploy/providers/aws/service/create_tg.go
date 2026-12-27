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

	"lvx-deploy/internal/awsapierr"
	"lvx-deploy/internal/defaults"
	awstags "lvx-deploy/internal/deploy/providers/aws/tags"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/autoscaling"
	"github.com/aws/aws-sdk-go-v2/service/elasticloadbalancingv2"
	elbtypes "github.com/aws/aws-sdk-go-v2/service/elasticloadbalancingv2/types"
)

// serviceTGName returns the canonical target group name for the service.
// AWS restricts target group names to ≤32 characters (alphanumeric + hyphens).
// Service IDs have the form "srv-<8chars>" (12 chars), so the combined name is ≤21 chars.
func serviceTGName(projectID, serviceID string) string {
	return defaults.ServiceAWSResourceName(projectID, serviceID)
}

// containerPort returns the inference/upstream port from the linked image snapshot.
func (d *Deployer) containerPort() int32 {
	if d.service.BoundImage.ContainerPort > 0 {
		return int32(d.service.BoundImage.ContainerPort)
	}
	return 8000
}

// listenPort returns the ALB-facing lvx-auth port from the linked image snapshot.
func (d *Deployer) listenPort() int32 {
	if d.service.BoundImage.ListenPort > 0 {
		return int32(d.service.BoundImage.ListenPort)
	}
	return int32(defaults.ServiceAuthListenPort)
}

// containerHealthPath returns the health check path from the linked image snapshot.
func (d *Deployer) containerHealthPath() string {
	if d.service.BoundImage.ContainerHealthPath != "" {
		return d.service.BoundImage.ContainerHealthPath
	}
	return "/health"
}

// createServiceTargetGroup creates an Instance-type ALB target group for the service.
//
// The target type is Instance (not IP) because the service runs on EC2 instances
// inside an Auto Scaling Group, unlike ECS Fargate tasks which use IP target type.
// Port is the lvx-auth listen port (not the upstream inference port).
func (d *Deployer) createServiceTargetGroup(ctx context.Context) error {
	elbv2Client, err := d.elbClient()
	if err != nil {
		return err
	}

	name := serviceTGName(d.provider.ProjectID(), d.service.ID)
	port := d.listenPort()

	if d.state.TargetGroupARN != "" {
		out, descErr := elbv2Client.DescribeTargetGroups(ctx, &elasticloadbalancingv2.DescribeTargetGroupsInput{
			TargetGroupArns: []string{d.state.TargetGroupARN},
		})
		if descErr == nil && len(out.TargetGroups) > 0 {
			existing := out.TargetGroups[0]
			if aws.ToInt32(existing.Port) == port {
				d.state.TargetGroupPort = port
				d.state.TargetGroupPortOK = true
				return nil
			}
			// Port is immutable on ELBv2 target groups - detach, delete, recreate.
			if err := d.detachAndDeleteTargetGroup(ctx, d.state.TargetGroupARN); err != nil {
				return err
			}
			d.state.TargetGroupARN = ""
		}
	}

	result, err := elbv2Client.CreateTargetGroup(ctx, &elasticloadbalancingv2.CreateTargetGroupInput{
		Name:       aws.String(name),
		Protocol:   elbtypes.ProtocolEnumHttp,
		Port:       aws.Int32(port),
		VpcId:      aws.String(d.state.VpcID),
		TargetType: elbtypes.TargetTypeEnumInstance, // EC2/ASG-based service

		// Health check hits lvx-auth :8080/health (sidecar probes upstream quietly)
		HealthCheckEnabled:         aws.Bool(true),
		HealthCheckProtocol:        elbtypes.ProtocolEnumHttp,
		HealthCheckPath:            aws.String(d.containerHealthPath()),
		HealthCheckIntervalSeconds: aws.Int32(30),
		HealthCheckTimeoutSeconds:  aws.Int32(5),
		HealthyThresholdCount:      aws.Int32(2),
		UnhealthyThresholdCount:    aws.Int32(3),

		Tags: awstags.ToELBV2Tags(
			awstags.WithName(
				d.lvxTagMap("target_group", nil),
				name,
			),
		),
	})
	if err != nil {
		// Name collision with a wrong-port TG left behind - delete and retry once.
		if existingARN, findErr := d.findServiceTargetGroupARNByName(ctx, elbv2Client, name); findErr == nil && existingARN != "" {
			if delErr := d.detachAndDeleteTargetGroup(ctx, existingARN); delErr != nil {
				return fmt.Errorf("failed to create service target group (and replace existing): %w / %v", err, delErr)
			}
			result, err = elbv2Client.CreateTargetGroup(ctx, &elasticloadbalancingv2.CreateTargetGroupInput{
				Name:                       aws.String(name),
				Protocol:                   elbtypes.ProtocolEnumHttp,
				Port:                       aws.Int32(port),
				VpcId:                      aws.String(d.state.VpcID),
				TargetType:                 elbtypes.TargetTypeEnumInstance,
				HealthCheckEnabled:         aws.Bool(true),
				HealthCheckProtocol:        elbtypes.ProtocolEnumHttp,
				HealthCheckPath:            aws.String(d.containerHealthPath()),
				HealthCheckIntervalSeconds: aws.Int32(30),
				HealthCheckTimeoutSeconds:  aws.Int32(5),
				HealthyThresholdCount:      aws.Int32(2),
				UnhealthyThresholdCount:    aws.Int32(3),
				Tags: awstags.ToELBV2Tags(
					awstags.WithName(
						d.lvxTagMap("target_group", nil),
						name,
					),
				),
			})
		}
		if err != nil {
			return fmt.Errorf("failed to create service target group: %w", err)
		}
	}

	if len(result.TargetGroups) == 0 {
		return fmt.Errorf("no target group was created")
	}

	d.state.TargetGroupARN = aws.ToString(result.TargetGroups[0].TargetGroupArn)
	d.state.TargetGroupPort = port
	d.state.TargetGroupPortOK = true

	return nil
}

func (d *Deployer) findServiceTargetGroupARNByName(ctx context.Context, elbv2Client ELBMutationAPI, name string) (string, error) {
	out, err := elbv2Client.DescribeTargetGroups(ctx, &elasticloadbalancingv2.DescribeTargetGroupsInput{
		Names: []string{name},
	})
	if err != nil {
		return "", err
	}
	if len(out.TargetGroups) == 0 {
		return "", nil
	}
	return aws.ToString(out.TargetGroups[0].TargetGroupArn), nil
}

// detachAndDeleteTargetGroup removes the TG from the service ASG (if attached) then deletes it.
func (d *Deployer) detachAndDeleteTargetGroup(ctx context.Context, tgARN string) error {
	if tgARN == "" {
		return nil
	}
	if d.state.AutoScalingGroupName != "" {
		asgClient, err := d.asgClient()
		if err == nil {
			_, _ = asgClient.DetachLoadBalancerTargetGroups(ctx, &autoscaling.DetachLoadBalancerTargetGroupsInput{
				AutoScalingGroupName: aws.String(d.state.AutoScalingGroupName),
				TargetGroupARNs:      []string{tgARN},
			})
		}
	}
	elbv2Client, err := d.elbClient()
	if err != nil {
		return err
	}
	_, err = elbv2Client.DeleteTargetGroup(ctx, &elasticloadbalancingv2.DeleteTargetGroupInput{
		TargetGroupArn: aws.String(tgARN),
	})
	if err != nil && !awsapierr.NotFound(err) {
		return fmt.Errorf("delete target group %s: %w", tgARN, err)
	}
	return nil
}
