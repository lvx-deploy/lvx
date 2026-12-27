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
	"lvx-deploy/internal/awsapierr"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/autoscaling"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	"github.com/aws/aws-sdk-go-v2/service/iam"

	"context"
	"fmt"
)

func (d *Deleter) deleteLaunchTemplate(ctx context.Context, ltID string) error {
	_, err := d.ec2.DeleteLaunchTemplate(ctx, &ec2.DeleteLaunchTemplateInput{LaunchTemplateId: aws.String(ltID)})
	if awsapierr.NotFound(err) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("failed to delete launch template %s: %w", ltID, err)
	}
	return nil
}

func (d *Deleter) deleteAutoScalingGroup(ctx context.Context, asgName string) error {
	if d.asg == nil {
		return fmt.Errorf("autoscaling client not configured")
	}
	_, err := d.asg.DeleteAutoScalingGroup(ctx, &autoscaling.DeleteAutoScalingGroupInput{
		AutoScalingGroupName: aws.String(asgName),
		ForceDelete:          aws.Bool(true),
	})
	if awsapierr.NotFound(err) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("failed to delete auto scaling group %s: %w", asgName, err)
	}

	// ForceDelete was accepted. Do not wait for instance termination - prune is
	// multi-pass, and dependents (LT/SG/IAM) finish on a later run once the ASG is gone.
	out, descErr := d.asg.DescribeAutoScalingGroups(ctx, &autoscaling.DescribeAutoScalingGroupsInput{
		AutoScalingGroupNames: []string{asgName},
	})
	if awsapierr.NotFound(descErr) {
		return nil
	}
	if descErr != nil {
		// Delete already accepted; treat describe failures as still-pending.
		return &pendingDeletionError{message: fmt.Sprintf(
			"deletion initiated for auto scaling group %s; AWS is finishing termination asynchronously", asgName)}
	}
	if len(out.AutoScalingGroups) == 0 {
		return nil
	}
	return &pendingDeletionError{message: fmt.Sprintf(
		"deletion initiated for auto scaling group %s; AWS is finishing termination asynchronously", asgName)}
}

// deleteServiceIAMRole removes the IAM role and its associated instance profile created by
// LVX Deploy for the service. The role name and instance profile name share the same value
// (both derived from the service ID as lvx-<serviceID>). The deletion sequence
// mirrors what the service deployer does when tearing down a service normally:
//  1. Remove the role from the instance profile
//  2. Delete the instance profile
//  3. Detach all managed policies from the role
//  4. Delete all inline policies from the role
//  5. Delete the role itself
func (d *Deleter) deleteServiceIAMRole(ctx context.Context, roleName string) error {
	if d.iam == nil {
		return fmt.Errorf("IAM client not configured")
	}

	// The instance profile name matches the role name for LVX-managed service resources.
	profileName := roleName

	// 1. Remove role from instance profile (no-op if already removed or profile gone).
	_, err := d.iam.RemoveRoleFromInstanceProfile(ctx, &iam.RemoveRoleFromInstanceProfileInput{
		InstanceProfileName: aws.String(profileName),
		RoleName:            aws.String(roleName),
	})
	if err != nil && !awsapierr.NotFound(err) {
		return fmt.Errorf("failed to remove role %q from instance profile %q: %w", roleName, profileName, err)
	}

	// 2. Delete the instance profile.
	_, err = d.iam.DeleteInstanceProfile(ctx, &iam.DeleteInstanceProfileInput{
		InstanceProfileName: aws.String(profileName),
	})
	if err != nil && !awsapierr.NotFound(err) {
		return fmt.Errorf("failed to delete instance profile %q: %w", profileName, err)
	}

	// 3. Detach all managed policies.
	policiesOut, err := d.iam.ListAttachedRolePolicies(ctx, &iam.ListAttachedRolePoliciesInput{
		RoleName: aws.String(roleName),
	})
	if err != nil {
		if awsapierr.NotFound(err) {
			return nil // role already gone
		}
		return fmt.Errorf("failed to list attached policies on role %q: %w", roleName, err)
	}
	for _, p := range policiesOut.AttachedPolicies {
		_, err := d.iam.DetachRolePolicy(ctx, &iam.DetachRolePolicyInput{
			RoleName:  aws.String(roleName),
			PolicyArn: p.PolicyArn,
		})
		if err != nil && !awsapierr.NotFound(err) {
			return fmt.Errorf("failed to detach policy %q from role %q: %w", aws.ToString(p.PolicyArn), roleName, err)
		}
	}

	// 4. Delete all inline policies.
	inlineOut, err := d.iam.ListRolePolicies(ctx, &iam.ListRolePoliciesInput{
		RoleName: aws.String(roleName),
	})
	if err != nil {
		if awsapierr.NotFound(err) {
			return nil
		}
		return fmt.Errorf("failed to list inline policies on role %q: %w", roleName, err)
	}
	for _, policyName := range inlineOut.PolicyNames {
		policyName := policyName
		_, err := d.iam.DeleteRolePolicy(ctx, &iam.DeleteRolePolicyInput{
			RoleName:   aws.String(roleName),
			PolicyName: aws.String(policyName),
		})
		if err != nil && !awsapierr.NotFound(err) {
			return fmt.Errorf("failed to delete inline policy %q from role %q: %w", policyName, roleName, err)
		}
	}

	// 5. Delete the role.
	_, err = d.iam.DeleteRole(ctx, &iam.DeleteRoleInput{
		RoleName: aws.String(roleName),
	})
	if err != nil && !awsapierr.NotFound(err) {
		return fmt.Errorf("failed to delete IAM role %q: %w", roleName, err)
	}

	return nil
}

// deleteEphemeralInstance terminates a staging worker EC2 instance that has been
// identified as orphaned (service no longer in state, or stuck past the max wait window).
func (d *Deleter) deleteEphemeralInstance(ctx context.Context, instanceID string) error {
	_, err := d.ec2.TerminateInstances(ctx, &ec2.TerminateInstancesInput{
		InstanceIds: []string{instanceID},
	})
	if awsapierr.NotFound(err) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("failed to terminate ephemeral instance %s: %w", instanceID, err)
	}
	return nil
}
