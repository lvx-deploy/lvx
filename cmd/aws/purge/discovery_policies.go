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
	sdk "github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/iam"
	iamtypes "github.com/aws/aws-sdk-go-v2/service/iam/types"
	awstags "lvx-deploy/internal/deploy/providers/aws/tags"
	"strings"
)

type policyReader interface {
	ListPolicies(context.Context, *iam.ListPoliciesInput, ...func(*iam.Options)) (*iam.ListPoliciesOutput, error)
	ListPolicyTags(context.Context, *iam.ListPolicyTagsInput, ...func(*iam.Options)) (*iam.ListPolicyTagsOutput, error)
}

func policyCandidates(ctx context.Context, projectID string, c policyReader, bootstrapPresent bool) (map[string]struct{}, error) {
	found := map[string]struct{}{}
	var marker *string
	expected := map[string]bool{}
	for _, name := range []string{"LvxDeployBoundary-", "LvxDeployPolicyCore-", "LvxDeployPolicyNetwork-", "LvxDeployPolicyPlatform-"} {
		expected[name+projectID] = true
	}
	for {
		page, err := c.ListPolicies(ctx, &iam.ListPoliciesInput{Scope: iamtypes.PolicyScopeTypeLocal, Marker: marker})
		if err != nil {
			return nil, fmt.Errorf("list account IAM policies: %w", err)
		}
		if page == nil {
			return nil, fmt.Errorf("empty IAM policy listing")
		}
		for _, policy := range page.Policies {
			name := sdk.ToString(policy.PolicyName)
			id := sdk.ToString(policy.Arn)
			if expected[name] {
				if !bootstrapPresent {
					if id == "" {
						return nil, fmt.Errorf("project IAM policy missing ARN")
					}
					found["unclassified_iam_policy\t"+id] = struct{}{}
				}
				continue
			}
			if !strings.HasPrefix(strings.ToLower(name), "lvx") {
				continue
			}
			if id == "" {
				return nil, fmt.Errorf("IAM policy missing ARN")
			}
			tags := map[string]string{}
			var tagMarker *string
			for {
				t, e := c.ListPolicyTags(ctx, &iam.ListPolicyTagsInput{PolicyArn: sdk.String(id), Marker: tagMarker})
				if e != nil {
					return nil, fmt.Errorf("read IAM policy tags: %w", e)
				}
				if t == nil {
					return nil, fmt.Errorf("empty IAM policy tag response")
				}
				for _, tag := range t.Tags {
					tags[sdk.ToString(tag.Key)] = sdk.ToString(tag.Value)
				}
				if !t.IsTruncated {
					break
				}
				if t.Marker == nil || sdk.ToString(t.Marker) == sdk.ToString(tagMarker) {
					return nil, fmt.Errorf("invalid IAM policy tag pagination")
				}
				tagMarker = t.Marker
			}
			if awstags.BelongsToDeployProject(tags, projectID) {
				found["unclassified_iam_policy\t"+id] = struct{}{}
			}
		}
		if !page.IsTruncated {
			break
		}
		if page.Marker == nil || sdk.ToString(page.Marker) == sdk.ToString(marker) {
			return nil, fmt.Errorf("invalid IAM policy pagination")
		}
		marker = page.Marker
	}
	return found, nil
}
