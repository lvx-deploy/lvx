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
	"strings"

	sdk "github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/aws/arn"
	"github.com/aws/aws-sdk-go-v2/service/iam"
	"lvx-deploy/internal/awsapierr"
	awstags "lvx-deploy/internal/deploy/providers/aws/tags"
	purgecore "lvx-deploy/internal/purge"
)

type IAMAPI interface {
	GetRole(context.Context, *iam.GetRoleInput, ...func(*iam.Options)) (*iam.GetRoleOutput, error)
	ListRoleTags(context.Context, *iam.ListRoleTagsInput, ...func(*iam.Options)) (*iam.ListRoleTagsOutput, error)
	ListInstanceProfilesForRole(context.Context, *iam.ListInstanceProfilesForRoleInput, ...func(*iam.Options)) (*iam.ListInstanceProfilesForRoleOutput, error)
	ListInstanceProfileTags(context.Context, *iam.ListInstanceProfileTagsInput, ...func(*iam.Options)) (*iam.ListInstanceProfileTagsOutput, error)
	ListAttachedRolePolicies(context.Context, *iam.ListAttachedRolePoliciesInput, ...func(*iam.Options)) (*iam.ListAttachedRolePoliciesOutput, error)
	ListRolePolicies(context.Context, *iam.ListRolePoliciesInput, ...func(*iam.Options)) (*iam.ListRolePoliciesOutput, error)
	RemoveRoleFromInstanceProfile(context.Context, *iam.RemoveRoleFromInstanceProfileInput, ...func(*iam.Options)) (*iam.RemoveRoleFromInstanceProfileOutput, error)
	DeleteInstanceProfile(context.Context, *iam.DeleteInstanceProfileInput, ...func(*iam.Options)) (*iam.DeleteInstanceProfileOutput, error)
	DetachRolePolicy(context.Context, *iam.DetachRolePolicyInput, ...func(*iam.Options)) (*iam.DetachRolePolicyOutput, error)
	DeleteRolePolicy(context.Context, *iam.DeleteRolePolicyInput, ...func(*iam.Options)) (*iam.DeleteRolePolicyOutput, error)
	DeleteRole(context.Context, *iam.DeleteRoleInput, ...func(*iam.Options)) (*iam.DeleteRoleOutput, error)
}

// DeleteProjectRole verifies role and all instance profiles before mutation.
// It refuses to detach or delete a profile owned by another project or one
// containing another role. The bootstrap roles are managed by CloudFormation.
func DeleteProjectRole(ctx context.Context, c IAMAPI, scope purgecore.Scope, name string) error {
	if c == nil || scope.AccountID == "" || scope.ProjectID == "" || !strings.HasPrefix(name, "lvx-"+scope.ProjectID+"-") {
		return fmt.Errorf("role is outside the reviewed project scope")
	}
	role, err := c.GetRole(ctx, &iam.GetRoleInput{RoleName: sdk.String(name)})
	if awsapierr.HasCode(err, "NoSuchEntity") {
		return nil
	}
	if err != nil {
		return fmt.Errorf("get project role: %w", err)
	}
	if role == nil || role.Role == nil || sdk.ToString(role.Role.RoleName) != name {
		return fmt.Errorf("cannot verify project role")
	}
	parsed, err := arn.Parse(sdk.ToString(role.Role.Arn))
	if err != nil || parsed.Service != "iam" || parsed.AccountID != scope.AccountID || !strings.HasPrefix(parsed.Resource, "role/") || !strings.HasSuffix(parsed.Resource, "/"+name) {
		return fmt.Errorf("role does not match the reviewed account")
	}
	tags := map[string]string{}
	var marker *string
	for {
		page, e := c.ListRoleTags(ctx, &iam.ListRoleTagsInput{RoleName: sdk.String(name), Marker: marker})
		if e != nil {
			return fmt.Errorf("list role tags: %w", e)
		}
		if page == nil {
			return fmt.Errorf("empty role tag response")
		}
		for _, tag := range page.Tags {
			tags[sdk.ToString(tag.Key)] = sdk.ToString(tag.Value)
		}
		if !page.IsTruncated {
			break
		}
		if page.Marker == nil || sdk.ToString(page.Marker) == sdk.ToString(marker) {
			return fmt.Errorf("invalid role tag pagination")
		}
		marker = page.Marker
	}
	if !awstags.BelongsToDeployProject(tags, scope.ProjectID) {
		return fmt.Errorf("role is not tagged as managed by this project")
	}
	// Validate the complete profile list before removing any role attachment.
	profiles := []string{}
	marker = nil
	for {
		page, e := c.ListInstanceProfilesForRole(ctx, &iam.ListInstanceProfilesForRoleInput{RoleName: sdk.String(name), Marker: marker})
		if e != nil {
			return fmt.Errorf("list role profiles: %w", e)
		}
		if page == nil {
			return fmt.Errorf("empty profile listing")
		}
		for _, p := range page.InstanceProfiles {
			n := sdk.ToString(p.InstanceProfileName)
			if n != name {
				return fmt.Errorf("role is attached to unexpected instance profile %q", n)
			}
			pARN, e := arn.Parse(sdk.ToString(p.Arn))
			if e != nil || pARN.Service != "iam" || pARN.AccountID != scope.AccountID || !strings.HasPrefix(pARN.Resource, "instance-profile/") || !strings.HasSuffix(pARN.Resource, "/"+n) {
				return fmt.Errorf("instance profile does not match the reviewed account")
			}
			for _, r := range p.Roles {
				if sdk.ToString(r.RoleName) != name {
					return fmt.Errorf("instance profile %s contains another role", n)
				}
			}
			profileTags := map[string]string{}
			var tagMarker *string
			for {
				t, e := c.ListInstanceProfileTags(ctx, &iam.ListInstanceProfileTagsInput{InstanceProfileName: sdk.String(n), Marker: tagMarker})
				if e != nil {
					return fmt.Errorf("list instance profile tags: %w", e)
				}
				if t == nil {
					return fmt.Errorf("empty instance profile tag response")
				}
				for _, tag := range t.Tags {
					profileTags[sdk.ToString(tag.Key)] = sdk.ToString(tag.Value)
				}
				if !t.IsTruncated {
					break
				}
				if t.Marker == nil || sdk.ToString(t.Marker) == sdk.ToString(tagMarker) {
					return fmt.Errorf("invalid instance profile tag pagination")
				}
				tagMarker = t.Marker
			}
			if !awstags.BelongsToDeployProject(profileTags, scope.ProjectID) {
				return fmt.Errorf("instance profile %s is not tagged as managed by this project", n)
			}
			profiles = append(profiles, n)
		}
		if !page.IsTruncated {
			break
		}
		if page.Marker == nil || sdk.ToString(page.Marker) == sdk.ToString(marker) {
			return fmt.Errorf("invalid instance profile pagination")
		}
		marker = page.Marker
	}
	// List all policies before starting deletion, to fail closed on read errors.
	policies := []string{}
	marker = nil
	for {
		p, e := c.ListAttachedRolePolicies(ctx, &iam.ListAttachedRolePoliciesInput{RoleName: sdk.String(name), Marker: marker})
		if e != nil {
			return fmt.Errorf("list attached role policies: %w", e)
		}
		if p == nil {
			return fmt.Errorf("empty attached policy listing")
		}
		for _, v := range p.AttachedPolicies {
			if sdk.ToString(v.PolicyArn) == "" {
				return fmt.Errorf("attached policy missing ARN")
			}
			policies = append(policies, sdk.ToString(v.PolicyArn))
		}
		if !p.IsTruncated {
			break
		}
		if p.Marker == nil || sdk.ToString(p.Marker) == sdk.ToString(marker) {
			return fmt.Errorf("invalid attached policy pagination")
		}
		marker = p.Marker
	}
	inline := []string{}
	marker = nil
	for {
		p, e := c.ListRolePolicies(ctx, &iam.ListRolePoliciesInput{RoleName: sdk.String(name), Marker: marker})
		if e != nil {
			return fmt.Errorf("list inline role policies: %w", e)
		}
		if p == nil {
			return fmt.Errorf("empty inline policy listing")
		}
		for _, n := range p.PolicyNames {
			if n == "" {
				return fmt.Errorf("inline policy missing name")
			}
			inline = append(inline, n)
		}
		if !p.IsTruncated {
			break
		}
		if p.Marker == nil || sdk.ToString(p.Marker) == sdk.ToString(marker) {
			return fmt.Errorf("invalid inline policy pagination")
		}
		marker = p.Marker
	}
	for _, p := range profiles {
		if _, err = c.RemoveRoleFromInstanceProfile(ctx, &iam.RemoveRoleFromInstanceProfileInput{RoleName: sdk.String(name), InstanceProfileName: sdk.String(p)}); err != nil && !awsapierr.HasCode(err, "NoSuchEntity") {
			return fmt.Errorf("remove role from instance profile: %w", err)
		}
		if _, err = c.DeleteInstanceProfile(ctx, &iam.DeleteInstanceProfileInput{InstanceProfileName: sdk.String(p)}); err != nil && !awsapierr.HasCode(err, "NoSuchEntity") {
			return fmt.Errorf("delete instance profile: %w", err)
		}
	}
	for _, p := range policies {
		if _, err = c.DetachRolePolicy(ctx, &iam.DetachRolePolicyInput{RoleName: sdk.String(name), PolicyArn: sdk.String(p)}); err != nil && !awsapierr.HasCode(err, "NoSuchEntity") {
			return fmt.Errorf("detach role policy: %w", err)
		}
	}
	for _, p := range inline {
		if _, err = c.DeleteRolePolicy(ctx, &iam.DeleteRolePolicyInput{RoleName: sdk.String(name), PolicyName: sdk.String(p)}); err != nil && !awsapierr.HasCode(err, "NoSuchEntity") {
			return fmt.Errorf("delete inline role policy: %w", err)
		}
	}
	_, err = c.DeleteRole(ctx, &iam.DeleteRoleInput{RoleName: sdk.String(name)})
	if awsapierr.HasCode(err, "NoSuchEntity") {
		return nil
	}
	if err != nil {
		return fmt.Errorf("delete project role: %w", err)
	}
	return nil
}
