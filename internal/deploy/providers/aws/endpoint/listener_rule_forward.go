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

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/elasticloadbalancingv2"
	elbtypes "github.com/aws/aws-sdk-go-v2/service/elasticloadbalancingv2/types"
)

func forwardTargetGroupARN(rule elbtypes.Rule) string {
	for _, action := range rule.Actions {
		if action.Type != elbtypes.ActionTypeEnumForward {
			continue
		}
		if action.TargetGroupArn != nil {
			return strings.TrimSpace(*action.TargetGroupArn)
		}
		if action.ForwardConfig != nil && len(action.ForwardConfig.TargetGroups) > 0 {
			if tg := action.ForwardConfig.TargetGroups[0].TargetGroupArn; tg != nil {
				return strings.TrimSpace(*tg)
			}
		}
	}
	return ""
}

func (d *Deployer) describeListenerRuleForwardTarget(ctx context.Context, elbv2Client listenerRuleAPI, ruleARN string) (string, error) {
	ruleARN = strings.TrimSpace(ruleARN)
	if ruleARN == "" {
		return "", nil
	}
	out, err := elbv2Client.DescribeRules(ctx, &elasticloadbalancingv2.DescribeRulesInput{
		RuleArns: []string{ruleARN},
	})
	if err != nil {
		return "", err
	}
	if len(out.Rules) == 0 {
		return "", nil
	}
	return forwardTargetGroupARN(out.Rules[0]), nil
}

func modifyListenerRuleForwardTarget(ctx context.Context, elbv2Client listenerRuleAPI, ruleARN, targetGroupARN string) error {
	ruleARN = strings.TrimSpace(ruleARN)
	targetGroupARN = strings.TrimSpace(targetGroupARN)
	if ruleARN == "" || targetGroupARN == "" {
		return fmt.Errorf("listener rule ARN and target group ARN are required to retarget forwarding")
	}
	_, err := elbv2Client.ModifyRule(ctx, &elasticloadbalancingv2.ModifyRuleInput{
		RuleArn: aws.String(ruleARN),
		Actions: []elbtypes.Action{
			{
				Type:           elbtypes.ActionTypeEnumForward,
				TargetGroupArn: aws.String(targetGroupARN),
			},
		},
	})
	if err != nil {
		return fmt.Errorf("failed to modify listener rule forward target: %w", err)
	}
	return nil
}
