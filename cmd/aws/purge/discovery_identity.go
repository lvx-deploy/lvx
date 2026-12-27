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
	"strings"

	"lvx-deploy/internal/cloudbootstrap"
	awstags "lvx-deploy/internal/deploy/providers/aws/tags"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	ec2types "github.com/aws/aws-sdk-go-v2/service/ec2/types"
	"github.com/aws/aws-sdk-go-v2/service/iam"
	"github.com/aws/aws-sdk-go-v2/service/secretsmanager"
)

type identityReader interface {
	ListRoles(context.Context, *iam.ListRolesInput, ...func(*iam.Options)) (*iam.ListRolesOutput, error)
	ListRoleTags(context.Context, *iam.ListRoleTagsInput, ...func(*iam.Options)) (*iam.ListRoleTagsOutput, error)
}
type secretReader interface {
	ListSecrets(context.Context, *secretsmanager.ListSecretsInput, ...func(*secretsmanager.Options)) (*secretsmanager.ListSecretsOutput, error)
}
type securityGroupReader interface {
	DescribeSecurityGroups(context.Context, *ec2.DescribeSecurityGroupsInput, ...func(*ec2.Options)) (*ec2.DescribeSecurityGroupsOutput, error)
}

func identityCandidates(ctx context.Context, projectID string, roles identityReader, secrets secretReader, groups securityGroupReader, bootstrapPresent bool) (map[string]struct{}, error) {
	found := map[string]struct{}{}
	// IAM is global. Read tags only for project-shaped role names; require tags as well.
	var marker *string
	rolePrefix := "lvx-" + projectID + "-"
	for {
		page, err := roles.ListRoles(ctx, &iam.ListRolesInput{Marker: marker})
		if err != nil {
			return nil, fmt.Errorf("list IAM roles: %w", err)
		}
		for _, role := range page.Roles {
			name := aws.ToString(role.RoleName)
			bootstrapRole := name == cloudbootstrap.AutomationRoleName(projectID) || name == cloudbootstrap.SessionRoleName(projectID)
			if !strings.HasPrefix(name, "lvx-") && !bootstrapRole {
				continue
			}
			tags := map[string]string{}
			var tagMarker *string
			for {
				tagPage, err := roles.ListRoleTags(ctx, &iam.ListRoleTagsInput{RoleName: aws.String(name), Marker: tagMarker})
				if err != nil {
					return nil, fmt.Errorf("read IAM role %s tags: %w", name, err)
				}
				for _, tag := range tagPage.Tags {
					tags[aws.ToString(tag.Key)] = aws.ToString(tag.Value)
				}
				if !tagPage.IsTruncated {
					break
				}
				if tagPage.Marker == nil || aws.ToString(tagPage.Marker) == "" {
					return nil, fmt.Errorf("truncated IAM role tag listing without marker")
				}
				tagMarker = tagPage.Marker
			}
			if awstags.BelongsToDeployProject(tags, projectID) {
				if bootstrapRole && bootstrapPresent {
					continue
				}
				if strings.HasPrefix(name, rolePrefix) {
					found["iam_role\t"+name] = struct{}{}
				} else {
					found["unclassified_iam\t"+name] = struct{}{}
				}
			} else if strings.HasPrefix(name, rolePrefix) || bootstrapRole {
				found["unclassified_iam\t"+name] = struct{}{}
			}
		}
		if !page.IsTruncated {
			break
		}
		if page.Marker == nil || aws.ToString(page.Marker) == "" {
			return nil, fmt.Errorf("truncated IAM role listing without marker")
		}
		marker = page.Marker
	}
	var next *string
	for {
		page, err := secrets.ListSecrets(ctx, &secretsmanager.ListSecretsInput{NextToken: next})
		if err != nil {
			return nil, fmt.Errorf("list project secrets: %w", err)
		}
		for _, secret := range page.SecretList {
			tags := map[string]string{}
			for _, tag := range secret.Tags {
				tags[aws.ToString(tag.Key)] = aws.ToString(tag.Value)
			}
			name := aws.ToString(secret.Name)
			if (strings.HasPrefix(name, "lvx-deploy/"+projectID+"/") || strings.HasPrefix(name, "ecr-pullthroughcache/lvx-deploy/"+projectID+"/")) && secret.DeletedDate == nil {
				if aws.ToString(secret.ARN) == "" {
					return nil, fmt.Errorf("project secret missing ARN")
				}
				kind := "secret"
				if !awstags.BelongsToDeployProject(tags, projectID) {
					kind = "unclassified_secret"
				}
				found[kind+"\t"+aws.ToString(secret.ARN)] = struct{}{}
			}
		}
		if page.NextToken == nil {
			break
		}
		next = page.NextToken
	}
	tagPrefix := awstags.Prefix

	next = nil
	for {
		page, err := groups.DescribeSecurityGroups(ctx, &ec2.DescribeSecurityGroupsInput{NextToken: next, Filters: []ec2types.Filter{
			{Name: aws.String("tag:" + tagPrefix + "managed"), Values: []string{"true"}},
			{Name: aws.String("tag:" + tagPrefix + "project_id"), Values: []string{projectID}},
			{Name: aws.String("tag:" + tagPrefix + "component"), Values: []string{"project"}},
		}})
		if err != nil {
			return nil, fmt.Errorf("list project worker security groups: %w", err)
		}
		for _, group := range page.SecurityGroups {
			tags := map[string]string{}
			for _, tag := range group.Tags {
				tags[aws.ToString(tag.Key)] = aws.ToString(tag.Value)
			}
			if awstags.BelongsToDeployProject(tags, projectID) && awstags.TagValue(tags, "component") == "project" && aws.ToString(group.GroupId) != "" {
				found["security_group\t"+aws.ToString(group.GroupId)] = struct{}{}
			}
		}
		if page.NextToken == nil {
			break
		}
		next = page.NextToken
	}

	return found, nil
}
