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
	"github.com/aws/aws-sdk-go-v2/service/elasticloadbalancingv2"
	"github.com/aws/aws-sdk-go-v2/service/wafv2"
	awstags "lvx-deploy/internal/deploy/providers/aws/tags"
)

type edgeReader interface {
	DescribeLoadBalancers(context.Context, *elasticloadbalancingv2.DescribeLoadBalancersInput, ...func(*elasticloadbalancingv2.Options)) (*elasticloadbalancingv2.DescribeLoadBalancersOutput, error)
	DescribeTargetGroups(context.Context, *elasticloadbalancingv2.DescribeTargetGroupsInput, ...func(*elasticloadbalancingv2.Options)) (*elasticloadbalancingv2.DescribeTargetGroupsOutput, error)
	DescribeListeners(context.Context, *elasticloadbalancingv2.DescribeListenersInput, ...func(*elasticloadbalancingv2.Options)) (*elasticloadbalancingv2.DescribeListenersOutput, error)
	DescribeRules(context.Context, *elasticloadbalancingv2.DescribeRulesInput, ...func(*elasticloadbalancingv2.Options)) (*elasticloadbalancingv2.DescribeRulesOutput, error)
	DescribeTags(context.Context, *elasticloadbalancingv2.DescribeTagsInput, ...func(*elasticloadbalancingv2.Options)) (*elasticloadbalancingv2.DescribeTagsOutput, error)
}

type wafAssociationReader interface {
	GetWebACLForResource(context.Context, *wafv2.GetWebACLForResourceInput, ...func(*wafv2.Options)) (*wafv2.GetWebACLForResourceOutput, error)
}

func edgeOwned(ctx context.Context, c edgeReader, projectID, id string) (bool, error) {
	if id == "" {
		return false, fmt.Errorf("edge resource missing ARN")
	}
	out, err := c.DescribeTags(ctx, &elasticloadbalancingv2.DescribeTagsInput{ResourceArns: []string{id}})
	if err != nil {
		return false, fmt.Errorf("read edge resource tags: %w", err)
	}
	if out == nil || len(out.TagDescriptions) != 1 || sdk.ToString(out.TagDescriptions[0].ResourceArn) != id {
		return false, fmt.Errorf("cannot verify edge resource tags")
	}
	tags := map[string]string{}
	for _, tag := range out.TagDescriptions[0].Tags {
		tags[sdk.ToString(tag.Key)] = sdk.ToString(tag.Value)
	}
	return awstags.BelongsToDeployProject(tags, projectID), nil
}

// edgeCandidates paginates project edge resources and reports foreign listener
// dependencies on a managed ALB as blockers rather than implicitly removing them.
func edgeCandidates(ctx context.Context, projectID string, c edgeReader, waf wafAssociationReader, ownedWAF map[string]struct{}) (map[string]struct{}, error) {
	found := map[string]struct{}{}
	var marker *string
	for {
		page, err := c.DescribeLoadBalancers(ctx, &elasticloadbalancingv2.DescribeLoadBalancersInput{Marker: marker})
		if err != nil {
			return nil, fmt.Errorf("list load balancers: %w", err)
		}
		if page == nil {
			return nil, fmt.Errorf("empty load balancer listing")
		}
		for _, lb := range page.LoadBalancers {
			lbARN := sdk.ToString(lb.LoadBalancerArn)
			owned, err := edgeOwned(ctx, c, projectID, lbARN)
			if err != nil {
				return nil, err
			}
			if !owned {
				continue
			}
			found["load_balancer\t"+lbARN] = struct{}{}
			association, err := waf.GetWebACLForResource(ctx, &wafv2.GetWebACLForResourceInput{ResourceArn: sdk.String(lbARN)})
			if err != nil {
				return nil, fmt.Errorf("inspect load balancer WAF association: %w", err)
			}
			if association == nil {
				return nil, fmt.Errorf("empty WAF association response")
			}
			if association.WebACL != nil {
				acl := sdk.ToString(association.WebACL.ARN)
				if acl == "" {
					return nil, fmt.Errorf("WAF association missing ACL ARN")
				}
				if _, ok := ownedWAF["waf_web_acl\t"+acl]; !ok {
					found["unclassified_waf_association\t"+lbARN+" -> "+acl] = struct{}{}
				}
			}
			if err := collectListeners(ctx, c, projectID, lbARN, found); err != nil {
				return nil, err
			}
		}
		if page.NextMarker == nil || sdk.ToString(page.NextMarker) == "" {
			break
		}
		if sdk.ToString(page.NextMarker) == sdk.ToString(marker) {
			return nil, fmt.Errorf("invalid load balancer pagination")
		}
		marker = page.NextMarker
	}
	marker = nil
	for {
		page, err := c.DescribeTargetGroups(ctx, &elasticloadbalancingv2.DescribeTargetGroupsInput{Marker: marker})
		if err != nil {
			return nil, fmt.Errorf("list target groups: %w", err)
		}
		if page == nil {
			return nil, fmt.Errorf("empty target group listing")
		}
		for _, tg := range page.TargetGroups {
			id := sdk.ToString(tg.TargetGroupArn)
			owned, err := edgeOwned(ctx, c, projectID, id)
			if err != nil {
				return nil, err
			}
			if owned {
				found["target_group\t"+id] = struct{}{}
			}
		}
		if page.NextMarker == nil || sdk.ToString(page.NextMarker) == "" {
			break
		}
		if sdk.ToString(page.NextMarker) == sdk.ToString(marker) {
			return nil, fmt.Errorf("invalid target group pagination")
		}
		marker = page.NextMarker
	}
	return found, nil
}
func collectListeners(ctx context.Context, c edgeReader, projectID, lbARN string, found map[string]struct{}) error {
	var marker *string
	for {
		page, err := c.DescribeListeners(ctx, &elasticloadbalancingv2.DescribeListenersInput{LoadBalancerArn: sdk.String(lbARN), Marker: marker})
		if err != nil {
			return fmt.Errorf("list load balancer listeners: %w", err)
		}
		if page == nil {
			return fmt.Errorf("empty listener listing")
		}
		for _, listener := range page.Listeners {
			id := sdk.ToString(listener.ListenerArn)
			owned, err := edgeOwned(ctx, c, projectID, id)
			if err != nil {
				return err
			}
			if !owned {
				found["unclassified_edge\t"+id] = struct{}{}
				continue
			}
			found["listener\t"+id] = struct{}{}
			if err := collectRules(ctx, c, projectID, id, found); err != nil {
				return err
			}
		}
		if page.NextMarker == nil || sdk.ToString(page.NextMarker) == "" {
			break
		}
		if sdk.ToString(page.NextMarker) == sdk.ToString(marker) {
			return fmt.Errorf("invalid listener pagination")
		}
		marker = page.NextMarker
	}
	return nil
}
func collectRules(ctx context.Context, c edgeReader, projectID, listenerARN string, found map[string]struct{}) error {
	var marker *string
	for {
		page, err := c.DescribeRules(ctx, &elasticloadbalancingv2.DescribeRulesInput{ListenerArn: sdk.String(listenerARN), Marker: marker})
		if err != nil {
			return fmt.Errorf("list listener rules: %w", err)
		}
		if page == nil {
			return fmt.Errorf("empty listener rule listing")
		}
		for _, rule := range page.Rules {
			if sdk.ToBool(rule.IsDefault) {
				continue
			}
			id := sdk.ToString(rule.RuleArn)
			owned, err := edgeOwned(ctx, c, projectID, id)
			if err != nil {
				return err
			}
			if owned {
				found["listener_rule\t"+id] = struct{}{}
			} else {
				found["unclassified_edge\t"+id] = struct{}{}
			}
		}
		if page.NextMarker == nil || sdk.ToString(page.NextMarker) == "" {
			break
		}
		if sdk.ToString(page.NextMarker) == sdk.ToString(marker) {
			return fmt.Errorf("invalid listener rule pagination")
		}
		marker = page.NextMarker
	}
	return nil
}
