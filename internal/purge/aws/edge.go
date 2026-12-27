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
	"github.com/aws/aws-sdk-go-v2/service/elasticloadbalancingv2"
	"lvx-deploy/internal/awsapierr"
	awstags "lvx-deploy/internal/deploy/providers/aws/tags"
	purgecore "lvx-deploy/internal/purge"
	"strings"
)

type EdgeAPI interface {
	DescribeTags(context.Context, *elasticloadbalancingv2.DescribeTagsInput, ...func(*elasticloadbalancingv2.Options)) (*elasticloadbalancingv2.DescribeTagsOutput, error)
	DeleteRule(context.Context, *elasticloadbalancingv2.DeleteRuleInput, ...func(*elasticloadbalancingv2.Options)) (*elasticloadbalancingv2.DeleteRuleOutput, error)
	DeleteListener(context.Context, *elasticloadbalancingv2.DeleteListenerInput, ...func(*elasticloadbalancingv2.Options)) (*elasticloadbalancingv2.DeleteListenerOutput, error)
	DeleteLoadBalancer(context.Context, *elasticloadbalancingv2.DeleteLoadBalancerInput, ...func(*elasticloadbalancingv2.Options)) (*elasticloadbalancingv2.DeleteLoadBalancerOutput, error)
	DeleteTargetGroup(context.Context, *elasticloadbalancingv2.DeleteTargetGroupInput, ...func(*elasticloadbalancingv2.Options)) (*elasticloadbalancingv2.DeleteTargetGroupOutput, error)
}

// DeleteProjectEdge verifies scope and current tags for each exact target.
// Load balancer deletion is asynchronous and may remove its default listeners.
func DeleteProjectEdge(ctx context.Context, c EdgeAPI, scope purgecore.Scope, kind, resourceARN string) (bool, error) {
	if c == nil || scope.AccountID == "" || scope.Region == "" || scope.ProjectID == "" {
		return false, fmt.Errorf("verified edge scope and client are required")
	}
	prefixes := map[string]string{"listener_rule": "listener-rule/", "listener": "listener/", "load_balancer": "loadbalancer/", "target_group": "targetgroup/"}
	prefix, ok := prefixes[kind]
	if !ok {
		return false, fmt.Errorf("unsupported edge resource %q", kind)
	}
	parsed, err := arn.Parse(resourceARN)
	if err != nil || parsed.Service != "elasticloadbalancing" || parsed.Region != scope.Region || parsed.AccountID != scope.AccountID || !strings.HasPrefix(parsed.Resource, prefix) {
		return false, fmt.Errorf("edge resource is outside the reviewed AWS scope")
	}
	out, err := c.DescribeTags(ctx, &elasticloadbalancingv2.DescribeTagsInput{ResourceArns: []string{resourceARN}})
	if awsapierr.NotFound(err) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("read edge resource tags: %w", err)
	}
	if out == nil || len(out.TagDescriptions) != 1 || sdk.ToString(out.TagDescriptions[0].ResourceArn) != resourceARN {
		return false, fmt.Errorf("cannot verify edge resource tags")
	}
	tags := map[string]string{}
	for _, tag := range out.TagDescriptions[0].Tags {
		tags[sdk.ToString(tag.Key)] = sdk.ToString(tag.Value)
	}
	if !awstags.BelongsToDeployProject(tags, scope.ProjectID) {
		return false, fmt.Errorf("edge resource is not tagged as managed by this project")
	}
	switch kind {
	case "listener_rule":
		_, err = c.DeleteRule(ctx, &elasticloadbalancingv2.DeleteRuleInput{RuleArn: sdk.String(resourceARN)})
	case "listener":
		_, err = c.DeleteListener(ctx, &elasticloadbalancingv2.DeleteListenerInput{ListenerArn: sdk.String(resourceARN)})
	case "load_balancer":
		_, err = c.DeleteLoadBalancer(ctx, &elasticloadbalancingv2.DeleteLoadBalancerInput{LoadBalancerArn: sdk.String(resourceARN)})
	case "target_group":
		_, err = c.DeleteTargetGroup(ctx, &elasticloadbalancingv2.DeleteTargetGroupInput{TargetGroupArn: sdk.String(resourceARN)})
	}
	if awsapierr.NotFound(err) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("delete project edge resource: %w", err)
	}
	return kind == "load_balancer", nil
}
