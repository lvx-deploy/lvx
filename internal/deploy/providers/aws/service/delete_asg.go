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
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/autoscaling"

	deploymeta "lvx-deploy/internal/deploy/deployment"
)

const (
	asgDeletePollInterval = 15 * time.Second
	// ForceDelete still waits on ALB connection draining (default 300s) plus
	// instance terminate; 10m was too tight for GPU instances in practice.
	asgDeleteTimeout = 20 * time.Minute
)

// deleteAutoScalingGroup deletes the service's Auto Scaling Group and waits
// until all instances have been terminated.
//
// AWS requires the group to first be set to ForceDelete so that attached
// instances are terminated without waiting for health-check grace periods.
// The operation is idempotent: if the ASG name is unset or the group is no
// longer found it returns nil without error.
func (d *Deployer) deleteAutoScalingGroup(ctx context.Context) error {
	if err := d.initiateAutoScalingGroupDelete(ctx); err != nil {
		return err
	}
	if d.state.AutoScalingGroupName == "" {
		return nil
	}
	asgClient, err := d.asgClient()
	if err != nil {
		return err
	}
	return d.waitForASGDeleted(ctx, asgClient, d.state.AutoScalingGroupName)
}

// initiateAutoScalingGroupDelete issues ForceDelete and returns immediately.
// Used by the orchestrator's fan-out delete phase; dependents still require the
// ASG to be gone before LT/SG/IAM teardown.
func (d *Deployer) initiateAutoScalingGroupDelete(ctx context.Context) error {
	if d.state.AutoScalingGroupName == "" {
		return nil
	}

	asgClient, err := d.asgClient()
	if err != nil {
		return err
	}

	name := d.state.AutoScalingGroupName

	_, err = asgClient.DeleteAutoScalingGroup(ctx, &autoscaling.DeleteAutoScalingGroupInput{
		AutoScalingGroupName: aws.String(name),
		ForceDelete:          aws.Bool(true),
	})
	if err != nil {
		if awsapierr.NotFound(err) {
			return nil
		}
		return fmt.Errorf("failed to delete auto scaling group %q: %w", name, err)
	}
	return nil
}

// waitForASGDeleted polls until the named ASG no longer exists or until
// asgDeleteTimeout elapses.
func (d *Deployer) waitForASGDeleted(ctx context.Context, asgClient asgDescribeAPI, name string) error {
	deadline := time.Now().Add(asgDeleteTimeout)

	for {
		snap, err := DescribeASGDeletion(ctx, asgClient, name)
		if err != nil {
			return err
		}
		if snap.Gone {
			return nil
		}

		if time.Now().After(deadline) {
			return fmt.Errorf("timed out waiting for auto scaling group %q to be deleted", name)
		}

		select {
		case <-ctx.Done():
			return fmt.Errorf("cancelled while waiting for auto scaling group %q to be deleted: %w", name, ctx.Err())
		case <-time.After(asgDeletePollInterval):
		}
	}
}

// asgDescribeAPI is the Auto Scaling surface used to poll ASG deletion.
type asgDescribeAPI interface {
	DescribeAutoScalingGroups(ctx context.Context, params *autoscaling.DescribeAutoScalingGroupsInput, optFns ...func(*autoscaling.Options)) (*autoscaling.DescribeAutoScalingGroupsOutput, error)
}

// DescribeASGDeletion reports whether the named ASG still exists and how many
// instances remain. An empty name is treated as already gone.
func DescribeASGDeletion(ctx context.Context, asgClient asgDescribeAPI, name string) (deploymeta.ServiceASGDeletionSnapshot, error) {
	if name == "" {
		return deploymeta.ServiceASGDeletionSnapshot{Gone: true, Summary: "no ASG"}, nil
	}

	out, err := asgClient.DescribeAutoScalingGroups(ctx, &autoscaling.DescribeAutoScalingGroupsInput{
		AutoScalingGroupNames: []string{name},
	})
	if err != nil {
		if awsapierr.NotFound(err) {
			return deploymeta.ServiceASGDeletionSnapshot{Gone: true, Summary: "deleted"}, nil
		}
		return deploymeta.ServiceASGDeletionSnapshot{}, fmt.Errorf("failed to describe auto scaling group %q: %w", name, err)
	}

	if len(out.AutoScalingGroups) == 0 {
		return deploymeta.ServiceASGDeletionSnapshot{Gone: true, Summary: "deleted"}, nil
	}

	group := out.AutoScalingGroups[0]
	instances := len(group.Instances)
	summary := "deleting"
	if instances > 0 {
		summary = fmt.Sprintf("%d instance(s) terminating", instances)
	}
	return deploymeta.ServiceASGDeletionSnapshot{
		Gone:          false,
		InstanceCount: instances,
		Summary:       summary,
	}, nil
}
