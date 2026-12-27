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
	"strconv"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/elasticloadbalancingv2"
	elbtypes "github.com/aws/aws-sdk-go-v2/service/elasticloadbalancingv2/types"
)

type fakePriorityClient struct {
	rules []elbtypes.Rule
}

func (f *fakePriorityClient) DescribeRules(context.Context, *elasticloadbalancingv2.DescribeRulesInput, ...func(*elasticloadbalancingv2.Options)) (*elasticloadbalancingv2.DescribeRulesOutput, error) {
	return &elasticloadbalancingv2.DescribeRulesOutput{Rules: f.rules}, nil
}

func (f *fakePriorityClient) CreateRule(context.Context, *elasticloadbalancingv2.CreateRuleInput, ...func(*elasticloadbalancingv2.Options)) (*elasticloadbalancingv2.CreateRuleOutput, error) {
	return nil, nil
}

func (f *fakePriorityClient) ModifyRule(context.Context, *elasticloadbalancingv2.ModifyRuleInput, ...func(*elasticloadbalancingv2.Options)) (*elasticloadbalancingv2.ModifyRuleOutput, error) {
	return &elasticloadbalancingv2.ModifyRuleOutput{}, nil
}

func (f *fakePriorityClient) DeleteRule(context.Context, *elasticloadbalancingv2.DeleteRuleInput, ...func(*elasticloadbalancingv2.Options)) (*elasticloadbalancingv2.DeleteRuleOutput, error) {
	return nil, nil
}

func (f *fakePriorityClient) DescribeTags(context.Context, *elasticloadbalancingv2.DescribeTagsInput, ...func(*elasticloadbalancingv2.Options)) (*elasticloadbalancingv2.DescribeTagsOutput, error) {
	return &elasticloadbalancingv2.DescribeTagsOutput{}, nil
}

func TestPreferredListenerRulePriority_MoreSpecificLower(t *testing.T) {
	root := preferredListenerRulePriority("/")
	nested := preferredListenerRulePriority("/embeddings")
	if nested >= root {
		t.Fatalf("preferred(/embeddings)=%d should be < preferred(/)=%d", nested, root)
	}
}

func TestNextListenerRulePriorityForPath_SkipsUsed(t *testing.T) {
	preferred := preferredListenerRulePriority("/embeddings")
	client := &fakePriorityClient{
		rules: []elbtypes.Rule{
			{Priority: aws.String("default"), IsDefault: aws.Bool(true)},
			{Priority: aws.String(strconv.FormatInt(int64(preferred), 10))},
		},
	}

	got, err := nextListenerRulePriorityForPath(context.Background(), client, "arn:listener", "/embeddings")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got != preferred-1 {
		t.Fatalf("got priority %d, want %d", got, preferred-1)
	}
}
