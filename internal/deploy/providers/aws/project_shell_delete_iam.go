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
	"errors"
	"fmt"
	"strings"

	awssdk "github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/iam"
	"github.com/aws/smithy-go"
)

func deleteWorkerIAMRole(ctx context.Context, iamClient *iam.Client, roleName, profileName string) error {
	if profileName != "" {
		if err := removeRoleFromInstanceProfile(ctx, iamClient, profileName, roleName); err != nil {
			return err
		}
		if err := deleteInstanceProfile(ctx, iamClient, profileName); err != nil {
			return err
		}
	}

	if err := detachAllManagedPolicies(ctx, iamClient, roleName); err != nil {
		return err
	}
	if err := deleteAllInlinePolicies(ctx, iamClient, roleName); err != nil {
		return err
	}
	return deleteIAMRole(ctx, iamClient, roleName)
}

func removeRoleFromInstanceProfile(ctx context.Context, iamClient *iam.Client, profileName, roleName string) error {
	_, err := iamClient.RemoveRoleFromInstanceProfile(ctx, &iam.RemoveRoleFromInstanceProfileInput{
		InstanceProfileName: awssdk.String(profileName),
		RoleName:            awssdk.String(roleName),
	})
	if err != nil && !isIAMNotFoundError(err) {
		return fmt.Errorf("failed to remove role %q from instance profile %q: %w", roleName, profileName, err)
	}
	return nil
}

func deleteInstanceProfile(ctx context.Context, iamClient *iam.Client, profileName string) error {
	_, err := iamClient.DeleteInstanceProfile(ctx, &iam.DeleteInstanceProfileInput{
		InstanceProfileName: awssdk.String(profileName),
	})
	if err != nil && !isIAMNotFoundError(err) {
		return fmt.Errorf("failed to delete instance profile %q: %w", profileName, err)
	}
	return nil
}

func detachAllManagedPolicies(ctx context.Context, iamClient *iam.Client, roleName string) error {
	out, err := iamClient.ListAttachedRolePolicies(ctx, &iam.ListAttachedRolePoliciesInput{
		RoleName: awssdk.String(roleName),
	})
	if err != nil {
		if isIAMNotFoundError(err) {
			return nil
		}
		return fmt.Errorf("failed to list attached policies on role %q: %w", roleName, err)
	}

	for _, p := range out.AttachedPolicies {
		_, err := iamClient.DetachRolePolicy(ctx, &iam.DetachRolePolicyInput{
			RoleName:  awssdk.String(roleName),
			PolicyArn: p.PolicyArn,
		})
		if err != nil && !isIAMNotFoundError(err) {
			return fmt.Errorf("failed to detach policy %q from role %q: %w", awssdk.ToString(p.PolicyArn), roleName, err)
		}
	}
	return nil
}

func deleteAllInlinePolicies(ctx context.Context, iamClient *iam.Client, roleName string) error {
	out, err := iamClient.ListRolePolicies(ctx, &iam.ListRolePoliciesInput{
		RoleName: awssdk.String(roleName),
	})
	if err != nil {
		if isIAMNotFoundError(err) {
			return nil
		}
		return fmt.Errorf("failed to list inline policies on role %q: %w", roleName, err)
	}

	for _, name := range out.PolicyNames {
		_, err := iamClient.DeleteRolePolicy(ctx, &iam.DeleteRolePolicyInput{
			RoleName:   awssdk.String(roleName),
			PolicyName: awssdk.String(name),
		})
		if err != nil && !isIAMNotFoundError(err) {
			return fmt.Errorf("failed to delete inline policy %q from role %q: %w", name, roleName, err)
		}
	}
	return nil
}

func deleteIAMRole(ctx context.Context, iamClient *iam.Client, roleName string) error {
	_, err := iamClient.DeleteRole(ctx, &iam.DeleteRoleInput{
		RoleName: awssdk.String(roleName),
	})
	if err != nil && !isIAMNotFoundError(err) {
		return fmt.Errorf("failed to delete IAM role %q: %w", roleName, err)
	}
	return nil
}

func isIAMNotFoundError(err error) bool {
	if err == nil {
		return false
	}
	var apiErr smithy.APIError
	if errors.As(err, &apiErr) {
		code := strings.ToLower(apiErr.ErrorCode())
		if strings.Contains(code, "notfound") || strings.Contains(code, "not_found") || strings.Contains(code, "nosuchentity") {
			return true
		}
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "not found") || strings.Contains(msg, "nosuchentity")
}
