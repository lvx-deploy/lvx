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

package endpoint

import (
	"context"
	"fmt"
	"strings"

	awstags "lvx-deploy/internal/deploy/providers/aws/tags"
	"lvx-deploy/internal/httprouting"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/elasticloadbalancingv2"
	elbtypes "github.com/aws/aws-sdk-go-v2/service/elasticloadbalancingv2/types"
)

func (d *Deployer) createListenerRule(ctx context.Context) error {
	if d.state.Hostname != "" {
		if d.state.ListenerHTTPSARN != "" {
			d.state.ListenerARN = d.state.ListenerHTTPSARN
		}
	}
	if d.state.ListenerARN == "" {
		return fmt.Errorf("network listener ARN is required before creating listener rule")
	}
	if d.state.TargetGroupARN == "" {
		return fmt.Errorf("service target group ARN is required before creating listener rule")
	}

	elbv2Client, err := d.newELBV2ClientForRegion()
	if err != nil {
		return err
	}

	return d.createListenerRuleWithClient(ctx, elbv2Client)
}

func (d *Deployer) createListenerRuleWithClient(ctx context.Context, elbv2Client listenerRuleAPI) error {
	if ruleARN := strings.TrimSpace(d.state.ListenerRuleARN); ruleARN != "" {
		if d.networkRef != nil && httprouting.EndpointEdgeRoutingCurrent(d.networkRef, d.endpoint) {
			observedTG, err := d.describeListenerRuleForwardTarget(ctx, elbv2Client, ruleARN)
			if err != nil {
				return fmt.Errorf("failed to describe listener rule %s: %w", ruleARN, err)
			}
			d.state.ObservedRuleTargetGroupARN = observedTG
			desiredTG := strings.TrimSpace(d.state.TargetGroupARN)
			if observedTG != "" && desiredTG != "" && observedTG == desiredTG {
				return nil
			}
			if observedTG != "" && desiredTG != "" && observedTG != desiredTG {
				return fmt.Errorf("listener rule forwards to a different target group; run retarget step")
			}
		}
		d.state.ListenerRuleARN = ""
	}

	patterns := pathPatternsForPrefix(d.state.PathPrefix)
	conditions := []elbtypes.RuleCondition{
		{
			Field: aws.String("path-pattern"),
			PathPatternConfig: &elbtypes.PathPatternConditionConfig{
				Values: patterns,
			},
		},
	}
	if host := d.state.Hostname; host != "" {
		conditions = append([]elbtypes.RuleCondition{{
			Field: aws.String("host-header"),
			HostHeaderConfig: &elbtypes.HostHeaderConditionConfig{
				Values: []string{host},
			},
		}}, conditions...)
	}

	var lastErr error
	for attempt := 0; attempt < listenerRulePriorityAttempts; attempt++ {
		priority, err := nextListenerRulePriorityForPath(ctx, elbv2Client, d.state.ListenerARN, d.state.PathPrefix)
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
			Tags: awstags.ToELBV2Tags(d.lvxTagMap("listener_rule")),
		})
		if err != nil {
			if isPriorityInUseError(err) {
				lastErr = err
				continue
			}
			return fmt.Errorf("failed to create listener rule: %w", err)
		}

		if len(result.Rules) == 0 || result.Rules[0].RuleArn == nil {
			return fmt.Errorf("no listener rule ARN returned")
		}

		d.state.ListenerRuleARN = *result.Rules[0].RuleArn
		return nil
	}

	if lastErr != nil {
		return fmt.Errorf("failed to create listener rule after %d priority attempts: %w", listenerRulePriorityAttempts, lastErr)
	}
	return fmt.Errorf("failed to create listener rule: no available priority")
}
