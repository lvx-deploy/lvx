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
	"errors"
	"fmt"
	"strconv"

	deploymeta "lvx-deploy/internal/deploy/deployment"
	awstags "lvx-deploy/internal/deploy/providers/aws/tags"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/elasticloadbalancingv2"
	elbtypes "github.com/aws/aws-sdk-go-v2/service/elasticloadbalancingv2/types"
	"github.com/aws/smithy-go"
)

const (
	bootstrapListenerRulePriorityMin int32 = 1
	bootstrapListenerRulePriorityMax int32 = 99
	bootstrapListenerRuleAttempts          = 20
)

type bootstrapListenerRuleAPI interface {
	DescribeRules(ctx context.Context, params *elasticloadbalancingv2.DescribeRulesInput, optFns ...func(*elasticloadbalancingv2.Options)) (*elasticloadbalancingv2.DescribeRulesOutput, error)
	CreateRule(ctx context.Context, params *elasticloadbalancingv2.CreateRuleInput, optFns ...func(*elasticloadbalancingv2.Options)) (*elasticloadbalancingv2.CreateRuleOutput, error)
	DeleteRule(ctx context.Context, params *elasticloadbalancingv2.DeleteRuleInput, optFns ...func(*elasticloadbalancingv2.Options)) (*elasticloadbalancingv2.DeleteRuleOutput, error)
	DescribeTags(ctx context.Context, params *elasticloadbalancingv2.DescribeTagsInput, optFns ...func(*elasticloadbalancingv2.Options)) (*elasticloadbalancingv2.DescribeTagsOutput, error)
}

type bootstrapListenerRuleDiscoverAPI interface {
	DescribeRules(ctx context.Context, params *elasticloadbalancingv2.DescribeRulesInput, optFns ...func(*elasticloadbalancingv2.Options)) (*elasticloadbalancingv2.DescribeRulesOutput, error)
	DescribeTags(ctx context.Context, params *elasticloadbalancingv2.DescribeTagsInput, optFns ...func(*elasticloadbalancingv2.Options)) (*elasticloadbalancingv2.DescribeTagsOutput, error)
}

// createBootstrapListenerRule attaches an ephemeral HTTP listener rule that
// forwards /.lvx-deploy/bootstrap/<service-id> to the service target group so ALB
// health checks can mark targets healthy before any user-facing endpoint exists.
func (d *Deployer) createBootstrapListenerRule(ctx context.Context) error {
	if d.state.ListenerARN == "" {
		return fmt.Errorf("network listener ARN is required before creating temporary listener rule")
	}
	if d.state.TargetGroupARN == "" {
		return fmt.Errorf("target group ARN is not set; ensure the TG create step ran first")
	}

	path := deploymeta.ServiceBootstrapListenerRulePath(d.service.ID)
	if path == "" {
		return fmt.Errorf("service id is required for temporary listener rule path")
	}
	d.state.BootstrapListenerRulePath = path

	elbv2Client, err := d.elbClient()
	if err != nil {
		return err
	}

	if d.state.BootstrapListenerRuleARN != "" {
		return nil
	}
	if err := d.discoverBootstrapListenerRule(ctx, elbv2Client); err != nil {
		return err
	}
	if d.state.BootstrapListenerRuleARN != "" {
		return nil
	}

	return d.createBootstrapListenerRuleWithClient(ctx, elbv2Client, path)
}

func (d *Deployer) createBootstrapListenerRuleWithClient(ctx context.Context, elbv2Client bootstrapListenerRuleAPI, path string) error {
	patterns := bootstrapPathPatterns(path)
	conditions := []elbtypes.RuleCondition{
		{
			Field: aws.String("path-pattern"),
			PathPatternConfig: &elbtypes.PathPatternConditionConfig{
				Values: patterns,
			},
		},
	}

	var lastErr error
	for attempt := 0; attempt < bootstrapListenerRuleAttempts; attempt++ {
		priority, err := nextBootstrapListenerRulePriority(ctx, elbv2Client, d.state.ListenerARN)
		if err != nil {
			return err
		}

		result, err := elbv2Client.CreateRule(ctx, &elasticloadbalancingv2.CreateRuleInput{
			ListenerArn: aws.String(d.state.ListenerARN),
			Priority:    aws.Int32(priority),
			Conditions:  conditions,
			Actions: []elbtypes.Action{
				{
					Type:           elbtypes.ActionTypeEnumForward,
					TargetGroupArn: aws.String(d.state.TargetGroupARN),
				},
			},
			Tags: awstags.ToELBV2Tags(
				d.lvxTagMap("bootstrap_listener_rule", nil),
			),
		})
		if err != nil {
			if isBootstrapPriorityInUseError(err) {
				lastErr = err
				continue
			}
			return fmt.Errorf("failed to create temporary listener rule: %w", err)
		}
		if len(result.Rules) == 0 || result.Rules[0].RuleArn == nil {
			return fmt.Errorf("no temporary listener rule ARN returned")
		}
		d.state.BootstrapListenerRuleARN = *result.Rules[0].RuleArn
		d.state.BootstrapListenerRulePath = path
		return nil
	}

	if lastErr != nil {
		return fmt.Errorf("failed to create temporary listener rule after %d priority attempts: %w", bootstrapListenerRuleAttempts, lastErr)
	}
	return fmt.Errorf("failed to create temporary listener rule: no available priority")
}

func bootstrapPathPatterns(pathPrefix string) []string {
	if pathPrefix == "" || pathPrefix == "/" {
		return []string{"/*"}
	}
	if pathPrefix[len(pathPrefix)-1] == '/' {
		pathPrefix = pathPrefix[:len(pathPrefix)-1]
	}
	return []string{pathPrefix, pathPrefix + "/*"}
}

func nextBootstrapListenerRulePriority(ctx context.Context, elbv2Client bootstrapListenerRuleAPI, listenerARN string) (int32, error) {
	out, err := elbv2Client.DescribeRules(ctx, &elasticloadbalancingv2.DescribeRulesInput{
		ListenerArn: aws.String(listenerARN),
	})
	if err != nil {
		return 0, fmt.Errorf("failed to describe listener rules while choosing a priority for the temporary listener rule: %w", err)
	}

	used := make(map[int32]struct{}, len(out.Rules))
	for _, rule := range out.Rules {
		if rule.Priority == nil || *rule.Priority == "default" {
			continue
		}
		p, err := strconv.ParseInt(*rule.Priority, 10, 32)
		if err != nil {
			continue
		}
		used[int32(p)] = struct{}{}
	}

	for p := bootstrapListenerRulePriorityMin; p <= bootstrapListenerRulePriorityMax; p++ {
		if _, taken := used[p]; !taken {
			return p, nil
		}
	}
	return 0, fmt.Errorf("no available temporary listener rule priority in range %d-%d", bootstrapListenerRulePriorityMin, bootstrapListenerRulePriorityMax)
}

func isBootstrapPriorityInUseError(err error) bool {
	var apiErr smithy.APIError
	if errors.As(err, &apiErr) {
		return apiErr.ErrorCode() == "PriorityInUse"
	}
	return false
}
