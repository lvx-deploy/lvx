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
	"github.com/aws/aws-sdk-go-v2/service/wafv2"
	waftypes "github.com/aws/aws-sdk-go-v2/service/wafv2/types"
	"lvx-deploy/internal/awsapierr"
	awstags "lvx-deploy/internal/deploy/providers/aws/tags"
	purgecore "lvx-deploy/internal/purge"
)

type WAFAPI interface {
	ListTagsForResource(context.Context, *wafv2.ListTagsForResourceInput, ...func(*wafv2.Options)) (*wafv2.ListTagsForResourceOutput, error)
	GetWebACL(context.Context, *wafv2.GetWebACLInput, ...func(*wafv2.Options)) (*wafv2.GetWebACLOutput, error)
	DeleteWebACL(context.Context, *wafv2.DeleteWebACLInput, ...func(*wafv2.Options)) (*wafv2.DeleteWebACLOutput, error)
}

// DeleteProjectWebACL verifies the ACL itself and never disassociates it from
// other resources; AWS rejects deletion while an association remains.
func DeleteProjectWebACL(ctx context.Context, c WAFAPI, scope purgecore.Scope, aclARN string) error {
	if c == nil || scope.AccountID == "" || scope.Region == "" || scope.ProjectID == "" {
		return fmt.Errorf("verified WAF scope and client are required")
	}
	parsed, err := arn.Parse(aclARN)
	if err != nil || parsed.Service != "wafv2" || parsed.Region != scope.Region || parsed.AccountID != scope.AccountID {
		return fmt.Errorf("WAF ACL is outside the reviewed AWS scope")
	}
	parts := strings.Split(parsed.Resource, "/")
	if len(parts) != 4 || parts[0] != "regional" || parts[1] != "webacl" || parts[2] == "" || parts[3] == "" {
		return fmt.Errorf("invalid regional WAF ACL ARN")
	}
	tags := map[string]string{}
	var marker *string
	for {
		page, e := c.ListTagsForResource(ctx, &wafv2.ListTagsForResourceInput{ResourceARN: sdk.String(aclARN), NextMarker: marker})
		if awsapierr.HasCode(e, "WAFNonexistentItemException") {
			return nil
		}
		if e != nil {
			return fmt.Errorf("list WAF ACL tags: %w", e)
		}
		if page == nil {
			return fmt.Errorf("empty WAF tag response")
		}
		if page.TagInfoForResource != nil {
			for _, tag := range page.TagInfoForResource.TagList {
				tags[sdk.ToString(tag.Key)] = sdk.ToString(tag.Value)
			}
		}
		if page.NextMarker == nil || sdk.ToString(page.NextMarker) == "" {
			break
		}
		if sdk.ToString(page.NextMarker) == sdk.ToString(marker) {
			return fmt.Errorf("invalid WAF tag pagination")
		}
		marker = page.NextMarker
	}
	if !awstags.BelongsToDeployProject(tags, scope.ProjectID) {
		return fmt.Errorf("WAF ACL is not tagged as managed by this project")
	}
	out, err := c.GetWebACL(ctx, &wafv2.GetWebACLInput{Scope: waftypes.ScopeRegional, Name: sdk.String(parts[2]), Id: sdk.String(parts[3])})
	if awsapierr.HasCode(err, "WAFNonexistentItemException") {
		return nil
	}
	if err != nil {
		return fmt.Errorf("get project WAF ACL: %w", err)
	}
	if out == nil || out.WebACL == nil || sdk.ToString(out.WebACL.ARN) != aclARN || sdk.ToString(out.LockToken) == "" {
		return fmt.Errorf("cannot verify project WAF ACL and lock token")
	}
	_, err = c.DeleteWebACL(ctx, &wafv2.DeleteWebACLInput{Scope: waftypes.ScopeRegional, Name: sdk.String(parts[2]), Id: sdk.String(parts[3]), LockToken: out.LockToken})
	if awsapierr.HasCode(err, "WAFNonexistentItemException") {
		return nil
	}
	if err != nil {
		return fmt.Errorf("delete project WAF ACL (check remaining associations): %w", err)
	}
	return nil
}
