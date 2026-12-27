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

	awstags "lvx-deploy/internal/deploy/providers/aws/tags"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/wafv2"
	waftypes "github.com/aws/aws-sdk-go-v2/service/wafv2/types"
)

type wafReader interface {
	ListWebACLs(context.Context, *wafv2.ListWebACLsInput, ...func(*wafv2.Options)) (*wafv2.ListWebACLsOutput, error)
	ListTagsForResource(context.Context, *wafv2.ListTagsForResourceInput, ...func(*wafv2.Options)) (*wafv2.ListTagsForResourceOutput, error)
}

func wafCandidates(ctx context.Context, projectID string, client wafReader) (map[string]struct{}, error) {
	found := make(map[string]struct{})
	var marker *string
	for {
		page, err := client.ListWebACLs(ctx, &wafv2.ListWebACLsInput{Scope: waftypes.ScopeRegional, NextMarker: marker})
		if err != nil {
			return nil, fmt.Errorf("list regional WAF web ACLs: %w", err)
		}
		for _, acl := range page.WebACLs {
			arn := aws.ToString(acl.ARN)
			if arn == "" {
				continue
			}
			tags := make(map[string]string)
			var tagMarker *string
			for {
				result, err := client.ListTagsForResource(ctx, &wafv2.ListTagsForResourceInput{ResourceARN: aws.String(arn), NextMarker: tagMarker})
				if err != nil {
					return nil, fmt.Errorf("read WAF web ACL %s tags: %w", arn, err)
				}
				if result.TagInfoForResource != nil {
					for _, tag := range result.TagInfoForResource.TagList {
						tags[aws.ToString(tag.Key)] = aws.ToString(tag.Value)
					}
				}
				if result.NextMarker == nil || aws.ToString(result.NextMarker) == "" {
					break
				}
				if aws.ToString(result.NextMarker) == aws.ToString(tagMarker) {
					return nil, fmt.Errorf("repeated WAF tag pagination marker")
				}
				tagMarker = result.NextMarker
			}
			if awstags.BelongsToDeployProject(tags, projectID) {
				found["waf_web_acl\t"+arn] = struct{}{}
			}
		}
		if page.NextMarker == nil || aws.ToString(page.NextMarker) == "" {
			break
		}
		if aws.ToString(page.NextMarker) == aws.ToString(marker) {
			return nil, fmt.Errorf("repeated WAF pagination marker")
		}
		marker = page.NextMarker
	}
	return found, nil
}
