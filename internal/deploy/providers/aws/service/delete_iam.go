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

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/iam"
)

// deleteIAMRole removes the IAM role and its associated instance profile for the service.
// It detaches all managed policies, deletes all inline policies, removes the role from
// the instance profile, then deletes both. No-ops if resources are already absent.
func (d *Deployer) deleteIAMRole(ctx context.Context) error {
	iamClient, err := d.iamClient()
	if err != nil {
		return err
	}

	roleName := iamRoleName(d.provider.ProjectID(), d.service.ID)
	profileName := iamInstanceProfileName(d.provider.ProjectID(), d.service.ID)

	if err := d.removeRoleFromInstanceProfile(ctx, iamClient, profileName, roleName); err != nil {
		return err
	}

	if err := d.deleteInstanceProfile(ctx, iamClient, profileName); err != nil {
		return err
	}

	if err := d.detachAllManagedPolicies(ctx, iamClient, roleName); err != nil {
		return err
	}

	if err := d.deleteAllInlinePolicies(ctx, iamClient, roleName); err != nil {
		return err
	}

	if err := d.deleteRole(ctx, iamClient, roleName); err != nil {
		return err
	}

	return nil
}

func (d *Deployer) removeRoleFromInstanceProfile(ctx context.Context, iamClient IAMMutationAPI, profileName, roleName string) error {
	_, err := iamClient.RemoveRoleFromInstanceProfile(ctx, &iam.RemoveRoleFromInstanceProfileInput{
		InstanceProfileName: aws.String(profileName),
		RoleName:            aws.String(roleName),
	})
	if err != nil && !awsapierr.NotFound(err) {
		return fmt.Errorf("failed to remove role %q from instance profile %q: %w", roleName, profileName, err)
	}

	return nil
}

func (d *Deployer) deleteInstanceProfile(ctx context.Context, iamClient IAMMutationAPI, profileName string) error {
	_, err := iamClient.DeleteInstanceProfile(ctx, &iam.DeleteInstanceProfileInput{
		InstanceProfileName: aws.String(profileName),
	})
	if err != nil && !awsapierr.NotFound(err) {
		return fmt.Errorf("failed to delete instance profile %q: %w", profileName, err)
	}

	return nil
}

func (d *Deployer) detachAllManagedPolicies(ctx context.Context, iamClient IAMMutationAPI, roleName string) error {
	out, err := iamClient.ListAttachedRolePolicies(ctx, &iam.ListAttachedRolePoliciesInput{
		RoleName: aws.String(roleName),
	})
	if err != nil {
		if awsapierr.NotFound(err) {
			return nil
		}
		return fmt.Errorf("failed to list attached policies on role %q: %w", roleName, err)
	}

	for _, p := range out.AttachedPolicies {
		_, err := iamClient.DetachRolePolicy(ctx, &iam.DetachRolePolicyInput{
			RoleName:  aws.String(roleName),
			PolicyArn: p.PolicyArn,
		})
		if err != nil && !awsapierr.NotFound(err) {
			return fmt.Errorf("failed to detach policy %q from role %q: %w", aws.ToString(p.PolicyArn), roleName, err)
		}
	}

	return nil
}

func (d *Deployer) deleteAllInlinePolicies(ctx context.Context, iamClient IAMMutationAPI, roleName string) error {
	out, err := iamClient.ListRolePolicies(ctx, &iam.ListRolePoliciesInput{
		RoleName: aws.String(roleName),
	})
	if err != nil {
		if awsapierr.NotFound(err) {
			return nil
		}
		return fmt.Errorf("failed to list inline policies on role %q: %w", roleName, err)
	}

	for _, name := range out.PolicyNames {
		name := name
		_, err := iamClient.DeleteRolePolicy(ctx, &iam.DeleteRolePolicyInput{
			RoleName:   aws.String(roleName),
			PolicyName: aws.String(name),
		})
		if err != nil && !awsapierr.NotFound(err) {
			return fmt.Errorf("failed to delete inline policy %q from role %q: %w", name, roleName, err)
		}
	}

	return nil
}

func (d *Deployer) deleteRole(ctx context.Context, iamClient IAMMutationAPI, roleName string) error {
	_, err := iamClient.DeleteRole(ctx, &iam.DeleteRoleInput{
		RoleName: aws.String(roleName),
	})
	if err != nil && !awsapierr.NotFound(err) {
		return fmt.Errorf("failed to delete IAM role %q: %w", roleName, err)
	}

	return nil
}
