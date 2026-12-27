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
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/elasticloadbalancingv2"
	elbv2types "github.com/aws/aws-sdk-go-v2/service/elasticloadbalancingv2/types"
)

type fakeServiceListenerRuleELBv2 struct {
	loadBalancers []elbv2types.LoadBalancer
	listeners     map[string][]elbv2types.Listener
	rules         map[string][]elbv2types.Rule
	tags          map[string][]elbv2types.Tag
}

func (f *fakeServiceListenerRuleELBv2) DescribeLoadBalancers(context.Context, *elasticloadbalancingv2.DescribeLoadBalancersInput, ...func(*elasticloadbalancingv2.Options)) (*elasticloadbalancingv2.DescribeLoadBalancersOutput, error) {
	return &elasticloadbalancingv2.DescribeLoadBalancersOutput{LoadBalancers: f.loadBalancers}, nil
}

func (f *fakeServiceListenerRuleELBv2) DescribeListeners(_ context.Context, in *elasticloadbalancingv2.DescribeListenersInput, _ ...func(*elasticloadbalancingv2.Options)) (*elasticloadbalancingv2.DescribeListenersOutput, error) {
	return &elasticloadbalancingv2.DescribeListenersOutput{Listeners: f.listeners[aws.ToString(in.LoadBalancerArn)]}, nil
}

func (f *fakeServiceListenerRuleELBv2) DescribeRules(_ context.Context, in *elasticloadbalancingv2.DescribeRulesInput, _ ...func(*elasticloadbalancingv2.Options)) (*elasticloadbalancingv2.DescribeRulesOutput, error) {
	return &elasticloadbalancingv2.DescribeRulesOutput{Rules: f.rules[aws.ToString(in.ListenerArn)]}, nil
}

func (f *fakeServiceListenerRuleELBv2) DescribeTargetGroups(context.Context, *elasticloadbalancingv2.DescribeTargetGroupsInput, ...func(*elasticloadbalancingv2.Options)) (*elasticloadbalancingv2.DescribeTargetGroupsOutput, error) {
	return &elasticloadbalancingv2.DescribeTargetGroupsOutput{}, nil
}

func (f *fakeServiceListenerRuleELBv2) DescribeTags(_ context.Context, in *elasticloadbalancingv2.DescribeTagsInput, _ ...func(*elasticloadbalancingv2.Options)) (*elasticloadbalancingv2.DescribeTagsOutput, error) {
	out := make([]elbv2types.TagDescription, 0, len(in.ResourceArns))
	for _, arn := range in.ResourceArns {
		out = append(out, elbv2types.TagDescription{
			ResourceArn: aws.String(arn),
			Tags:        f.tags[arn],
		})
	}
	return &elasticloadbalancingv2.DescribeTagsOutput{TagDescriptions: out}, nil
}

func TestScanServiceListenerRules_ReportsOrphanBootstrapRuleWhenServiceMissing(t *testing.T) {
	const (
		lbARN       = "arn:aws:elasticloadbalancing:us-west-2:123:loadbalancer/app/lvx/abc"
		listenerARN = "arn:aws:elasticloadbalancing:us-west-2:123:listener/app/lvx/abc/111"
		ruleARN     = "arn:aws:elasticloadbalancing:us-west-2:123:listener-rule/app/lvx/abc/111/222"
		keptRuleARN = "arn:aws:elasticloadbalancing:us-west-2:123:listener-rule/app/lvx/abc/111/333"
	)

	fake := &fakeServiceListenerRuleELBv2{
		loadBalancers: []elbv2types.LoadBalancer{
			{LoadBalancerArn: aws.String(lbARN)},
		},
		listeners: map[string][]elbv2types.Listener{
			lbARN: {{ListenerArn: aws.String(listenerARN)}},
		},
		rules: map[string][]elbv2types.Rule{
			listenerARN: {
				{RuleArn: aws.String(ruleARN), IsDefault: aws.Bool(false)},
				{RuleArn: aws.String(keptRuleARN), IsDefault: aws.Bool(false)},
				{RuleArn: aws.String(listenerARN + "/default"), IsDefault: aws.Bool(true)},
			},
		},
		tags: map[string][]elbv2types.Tag{
			ruleARN: {
				{Key: aws.String("lvx-deploy:managed"), Value: aws.String("true")},
				{Key: aws.String("lvx-deploy:project_id"), Value: aws.String("prj-test")},
				{Key: aws.String("lvx-deploy:component"), Value: aws.String("service")},
				{Key: aws.String("lvx-deploy:service_id"), Value: aws.String("srv-gone")},
				{Key: aws.String("lvx-deploy:resource"), Value: aws.String("bootstrap_listener_rule")},
			},
			keptRuleARN: {
				{Key: aws.String("lvx-deploy:managed"), Value: aws.String("true")},
				{Key: aws.String("lvx-deploy:project_id"), Value: aws.String("prj-test")},
				{Key: aws.String("lvx-deploy:component"), Value: aws.String("service")},
				{Key: aws.String("lvx-deploy:service_id"), Value: aws.String("srv-alive")},
				{Key: aws.String("lvx-deploy:resource"), Value: aws.String("bootstrap_listener_rule")},
			},
		},
	}

	scanner := &Scanner{
		projectID:  "prj-test",
		region:     "us-west-2",
		serviceIDs: map[string]struct{}{"srv-alive": {}},
		elbv2:      fake,
	}

	records, scanned, err := scanner.scanServiceListenerRules(context.Background())
	if err != nil {
		t.Fatalf("scanServiceListenerRules() error = %v", err)
	}
	if scanned != 2 {
		t.Fatalf("scanned=%d, want 2 non-default rules", scanned)
	}
	if len(records) != 1 {
		t.Fatalf("records=%d, want 1 orphan", len(records))
	}
	got := records[0]
	if got.ResourceType != "listener_rule" {
		t.Fatalf("ResourceType=%q", got.ResourceType)
	}
	if got.ResourceID != ruleARN {
		t.Fatalf("ResourceID=%q", got.ResourceID)
	}
	if got.ComponentID != "srv-gone" {
		t.Fatalf("ComponentID=%q", got.ComponentID)
	}
	if got.DeletionOrder != deletionOrderServiceListenerRule {
		t.Fatalf("DeletionOrder=%d, want %d", got.DeletionOrder, deletionOrderServiceListenerRule)
	}
	if got.DeletionOrder >= deletionOrderServiceTargetGroup {
		t.Fatalf("listener_rule order %d must be before target_group %d", got.DeletionOrder, deletionOrderServiceTargetGroup)
	}
}

func TestScanServiceListenerRules_ReportsOrphanWhenEndpointMissing(t *testing.T) {
	const (
		lbARN       = "arn:aws:elasticloadbalancing:us-west-2:123:loadbalancer/app/lvx/abc"
		listenerARN = "arn:aws:elasticloadbalancing:us-west-2:123:listener/app/lvx/abc/111"
		ruleARN     = "arn:aws:elasticloadbalancing:us-west-2:123:listener-rule/app/lvx/abc/111/444"
		keptRuleARN = "arn:aws:elasticloadbalancing:us-west-2:123:listener-rule/app/lvx/abc/111/555"
	)

	fake := &fakeServiceListenerRuleELBv2{
		loadBalancers: []elbv2types.LoadBalancer{
			{LoadBalancerArn: aws.String(lbARN)},
		},
		listeners: map[string][]elbv2types.Listener{
			lbARN: {{ListenerArn: aws.String(listenerARN)}},
		},
		rules: map[string][]elbv2types.Rule{
			listenerARN: {
				{RuleArn: aws.String(ruleARN), IsDefault: aws.Bool(false)},
				{RuleArn: aws.String(keptRuleARN), IsDefault: aws.Bool(false)},
			},
		},
		tags: map[string][]elbv2types.Tag{
			ruleARN: {
				{Key: aws.String("lvx-deploy:managed"), Value: aws.String("true")},
				{Key: aws.String("lvx-deploy:project_id"), Value: aws.String("prj-test")},
				{Key: aws.String("lvx-deploy:component"), Value: aws.String("endpoint")},
				{Key: aws.String("lvx-deploy:endpoint_id"), Value: aws.String("ept-gone")},
				{Key: aws.String("lvx-deploy:resource"), Value: aws.String("listener_rule")},
			},
			keptRuleARN: {
				{Key: aws.String("lvx-deploy:managed"), Value: aws.String("true")},
				{Key: aws.String("lvx-deploy:project_id"), Value: aws.String("prj-test")},
				{Key: aws.String("lvx-deploy:component"), Value: aws.String("endpoint")},
				{Key: aws.String("lvx-deploy:endpoint_id"), Value: aws.String("ept-alive")},
				{Key: aws.String("lvx-deploy:resource"), Value: aws.String("listener_rule")},
			},
		},
	}

	scanner := &Scanner{
		projectID:   "prj-test",
		region:      "us-west-2",
		endpointIDs: map[string]struct{}{"ept-alive": {}},
		elbv2:       fake,
	}

	records, scanned, err := scanner.scanServiceListenerRules(context.Background())
	if err != nil {
		t.Fatalf("scanServiceListenerRules() error = %v", err)
	}
	if scanned != 2 {
		t.Fatalf("scanned=%d, want 2", scanned)
	}
	if len(records) != 1 {
		t.Fatalf("records=%d, want 1 orphan", len(records))
	}
	if records[0].ComponentID != "ept-gone" {
		t.Fatalf("ComponentID=%q", records[0].ComponentID)
	}
	if records[0].DeletionOrder != deletionOrderEndpointListenerRule {
		t.Fatalf("DeletionOrder=%d", records[0].DeletionOrder)
	}
}

func TestScanServiceListenerRules_KeepsBootstrapRuleWhenServicePresent(t *testing.T) {
	const (
		lbARN       = "arn:aws:elasticloadbalancing:us-west-2:123:loadbalancer/app/lvx/abc"
		listenerARN = "arn:aws:elasticloadbalancing:us-west-2:123:listener/app/lvx/abc/111"
		ruleARN     = "arn:aws:elasticloadbalancing:us-west-2:123:listener-rule/app/lvx/abc/111/666"
	)

	fake := &fakeServiceListenerRuleELBv2{
		loadBalancers: []elbv2types.LoadBalancer{
			{LoadBalancerArn: aws.String(lbARN)},
		},
		listeners: map[string][]elbv2types.Listener{
			lbARN: {{ListenerArn: aws.String(listenerARN)}},
		},
		rules: map[string][]elbv2types.Rule{
			listenerARN: {
				{RuleArn: aws.String(ruleARN), IsDefault: aws.Bool(false)},
			},
		},
		tags: map[string][]elbv2types.Tag{
			ruleARN: {
				{Key: aws.String("lvx-deploy:managed"), Value: aws.String("true")},
				{Key: aws.String("lvx-deploy:project_id"), Value: aws.String("prj-test")},
				{Key: aws.String("lvx-deploy:component"), Value: aws.String("service")},
				{Key: aws.String("lvx-deploy:service_id"), Value: aws.String("srv-alive")},
				{Key: aws.String("lvx-deploy:resource"), Value: aws.String("bootstrap_listener_rule")},
			},
		},
	}

	scanner := &Scanner{
		projectID:  "prj-test",
		region:     "us-west-2",
		serviceIDs: map[string]struct{}{"srv-alive": {}},
		elbv2:      fake,
	}

	records, scanned, err := scanner.scanServiceListenerRules(context.Background())
	if err != nil {
		t.Fatalf("scanServiceListenerRules() error = %v", err)
	}
	if scanned != 1 {
		t.Fatalf("scanned=%d, want 1", scanned)
	}
	if len(records) != 0 {
		t.Fatalf("records=%d, want 0 (bootstrap rule for live service is not an orphan)", len(records))
	}
}
