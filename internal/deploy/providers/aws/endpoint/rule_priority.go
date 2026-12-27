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
	"errors"
	"fmt"
	"strconv"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/elasticloadbalancingv2"
	"github.com/aws/smithy-go"
)

const (
	endpointListenerRulePriorityMin int32 = 100
	endpointListenerRulePriorityMax int32 = 50000
	listenerRulePriorityAttempts          = 20
)

type listenerRuleAPI interface {
	DescribeRules(ctx context.Context, params *elasticloadbalancingv2.DescribeRulesInput, optFns ...func(*elasticloadbalancingv2.Options)) (*elasticloadbalancingv2.DescribeRulesOutput, error)
	CreateRule(ctx context.Context, params *elasticloadbalancingv2.CreateRuleInput, optFns ...func(*elasticloadbalancingv2.Options)) (*elasticloadbalancingv2.CreateRuleOutput, error)
	ModifyRule(ctx context.Context, params *elasticloadbalancingv2.ModifyRuleInput, optFns ...func(*elasticloadbalancingv2.Options)) (*elasticloadbalancingv2.ModifyRuleOutput, error)
	DeleteRule(ctx context.Context, params *elasticloadbalancingv2.DeleteRuleInput, optFns ...func(*elasticloadbalancingv2.Options)) (*elasticloadbalancingv2.DeleteRuleOutput, error)
	DescribeTags(ctx context.Context, params *elasticloadbalancingv2.DescribeTagsInput, optFns ...func(*elasticloadbalancingv2.Options)) (*elasticloadbalancingv2.DescribeTagsOutput, error)
}

// preferredListenerRulePriority returns the preferred ALB priority for a path prefix.
// More-specific paths prefer lower numbers so ALB evaluates them before "/".
func preferredListenerRulePriority(pathPrefix string) int32 {
	score := pathSpecificity(pathPrefix)
	preferred := endpointListenerRulePriorityMax - int32(score)
	if preferred < endpointListenerRulePriorityMin {
		return endpointListenerRulePriorityMin
	}
	return preferred
}

// nextListenerRulePriorityForPath returns an unused priority near the preferred
// specificity-based priority for the given path prefix.
func nextListenerRulePriorityForPath(ctx context.Context, elbv2Client listenerRuleAPI, listenerARN, pathPrefix string) (int32, error) {
	used, err := usedListenerRulePriorities(ctx, elbv2Client, listenerARN)
	if err != nil {
		return 0, err
	}

	preferred := preferredListenerRulePriority(pathPrefix)

	// Prefer scanning downward first so more-specific paths stay ahead of "/".
	for p := preferred; p >= endpointListenerRulePriorityMin; p-- {
		if _, taken := used[p]; !taken {
			return p, nil
		}
	}
	for p := preferred + 1; p <= endpointListenerRulePriorityMax; p++ {
		if _, taken := used[p]; !taken {
			return p, nil
		}
	}
	return 0, fmt.Errorf("no available listener rule priority in range %d-%d", endpointListenerRulePriorityMin, endpointListenerRulePriorityMax)
}

func usedListenerRulePriorities(ctx context.Context, elbv2Client listenerRuleAPI, listenerARN string) (map[int32]struct{}, error) {
	out, err := elbv2Client.DescribeRules(ctx, &elasticloadbalancingv2.DescribeRulesInput{
		ListenerArn: aws.String(listenerARN),
	})
	if err != nil {
		return nil, fmt.Errorf("failed to describe listener rules while allocating priority: %w", err)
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
	return used, nil
}

func isPriorityInUseError(err error) bool {
	var apiErr smithy.APIError
	if errors.As(err, &apiErr) {
		return apiErr.ErrorCode() == "PriorityInUse"
	}
	return false
}
