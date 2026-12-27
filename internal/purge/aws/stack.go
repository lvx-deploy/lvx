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
	"github.com/aws/aws-sdk-go-v2/service/cloudformation"
	cfntypes "github.com/aws/aws-sdk-go-v2/service/cloudformation/types"
	"lvx-deploy/internal/cloudbootstrap"
	awstags "lvx-deploy/internal/deploy/providers/aws/tags"
	purgecore "lvx-deploy/internal/purge"
	"strings"
)

type StackAPI interface {
	DescribeStacks(context.Context, *cloudformation.DescribeStacksInput, ...func(*cloudformation.Options)) (*cloudformation.DescribeStacksOutput, error)
	ListStackResources(context.Context, *cloudformation.ListStackResourcesInput, ...func(*cloudformation.Options)) (*cloudformation.ListStackResourcesOutput, error)
	DeleteStack(context.Context, *cloudformation.DeleteStackInput, ...func(*cloudformation.Options)) (*cloudformation.DeleteStackOutput, error)
}

// DeleteBootstrapStack verifies tags, exact identity, and every declared stack
// resource. Unknown stack resources are never implicitly deleted.
func DeleteBootstrapStack(ctx context.Context, c StackAPI, scope purgecore.Scope, stackARN string) (bool, error) {
	if c == nil || scope.AccountID == "" || scope.Region == "" || scope.ProjectID == "" {
		return false, fmt.Errorf("verified bootstrap stack scope and client are required")
	}
	parsed, err := arn.Parse(stackARN)
	expectedName := cloudbootstrap.BootstrapStackName(scope.ProjectID)
	if err != nil || parsed.Service != "cloudformation" || parsed.Region != scope.Region || parsed.AccountID != scope.AccountID || !strings.HasPrefix(parsed.Resource, "stack/"+expectedName+"/") {
		return false, fmt.Errorf("bootstrap stack is outside the reviewed AWS scope")
	}
	out, err := c.DescribeStacks(ctx, &cloudformation.DescribeStacksInput{StackName: sdk.String(stackARN)})
	if cloudbootstrap.IsCFNStackNotFound(err) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("describe bootstrap stack: %w", err)
	}
	if out == nil || len(out.Stacks) != 1 || sdk.ToString(out.Stacks[0].StackId) != stackARN || sdk.ToString(out.Stacks[0].StackName) != expectedName {
		return false, fmt.Errorf("cannot verify bootstrap stack")
	}
	tags := map[string]string{}
	for _, t := range out.Stacks[0].Tags {
		tags[sdk.ToString(t.Key)] = sdk.ToString(t.Value)
	}
	if !awstags.BelongsToDeployProject(tags, scope.ProjectID) {
		return false, fmt.Errorf("bootstrap stack is not tagged as managed by this project")
	}
	if out.Stacks[0].StackStatus == cfntypes.StackStatusDeleteInProgress {
		return true, nil
	}
	if out.Stacks[0].StackStatus == cfntypes.StackStatusDeleteComplete {
		return false, nil
	}
	allowed := map[string][2]string{
		"LvxDeployBoundaryPolicy": {"AWS::IAM::ManagedPolicy", "LvxDeployBoundary-" + scope.ProjectID},
		"LvxDeployPolicyCore":     {"AWS::IAM::ManagedPolicy", "LvxDeployPolicyCore-" + scope.ProjectID},
		"LvxDeployPolicyNetwork":  {"AWS::IAM::ManagedPolicy", "LvxDeployPolicyNetwork-" + scope.ProjectID},
		"LvxDeployPolicyPlatform": {"AWS::IAM::ManagedPolicy", "LvxDeployPolicyPlatform-" + scope.ProjectID},
		"LvxDeployAutomationRole": {"AWS::IAM::Role", "LvxDeployAutomationRole-" + scope.ProjectID},
		"LvxDeploySessionRole":    {"AWS::IAM::Role", "LvxDeploySessionRole-" + scope.ProjectID},
		"LvxDeploySessionProfile": {"AWS::IAM::InstanceProfile", "LvxDeploySessionProfile-" + scope.ProjectID},
	}
	var marker *string
	for {
		resources, err := c.ListStackResources(ctx, &cloudformation.ListStackResourcesInput{StackName: sdk.String(stackARN), NextToken: marker})
		if err != nil {
			return false, fmt.Errorf("inspect bootstrap stack resources: %w", err)
		}
		if resources == nil {
			return false, fmt.Errorf("empty bootstrap stack resource response")
		}
		for _, resource := range resources.StackResourceSummaries {
			logical := sdk.ToString(resource.LogicalResourceId)
			spec, ok := allowed[logical]
			physical := sdk.ToString(resource.PhysicalResourceId)
			if !ok || sdk.ToString(resource.ResourceType) != spec[0] || physical == "" {
				return false, fmt.Errorf("bootstrap stack contains an unrecognized resource %q", logical)
			}
			if spec[0] == "AWS::IAM::ManagedPolicy" {
				p, e := arn.Parse(physical)
				if e != nil || p.Service != "iam" || p.AccountID != scope.AccountID || p.Resource != "policy/"+spec[1] {
					return false, fmt.Errorf("bootstrap policy identity mismatch")
				}
			} else if physical != spec[1] {
				return false, fmt.Errorf("bootstrap IAM resource identity mismatch")
			}
		}
		if resources.NextToken == nil || sdk.ToString(resources.NextToken) == "" {
			break
		}
		if sdk.ToString(resources.NextToken) == sdk.ToString(marker) {
			return false, fmt.Errorf("invalid bootstrap stack resource pagination")
		}
		marker = resources.NextToken
	}
	_, err = c.DeleteStack(ctx, &cloudformation.DeleteStackInput{StackName: sdk.String(stackARN)})
	if cloudbootstrap.IsCFNStackNotFound(err) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("delete bootstrap stack: %w", err)
	}
	return true, nil
}
