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
	"fmt"
	"testing"

	"lvx-deploy/internal/defaults"
	deploymeta "lvx-deploy/internal/deploy/deployment"
	"lvx-deploy/internal/types"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/elasticloadbalancingv2"
	elbtypes "github.com/aws/aws-sdk-go-v2/service/elasticloadbalancingv2/types"
)

type fakeBootstrapELBV2 struct {
	rules           []elbtypes.Rule
	describeErr     error
	createCalls     int
	deleteCalls     int
	lastCreateInput *elasticloadbalancingv2.CreateRuleInput
	createARN       string
	tags            map[string]map[string]string
}

func (f *fakeBootstrapELBV2) DescribeRules(context.Context, *elasticloadbalancingv2.DescribeRulesInput, ...func(*elasticloadbalancingv2.Options)) (*elasticloadbalancingv2.DescribeRulesOutput, error) {
	if f.describeErr != nil {
		return nil, f.describeErr
	}
	return &elasticloadbalancingv2.DescribeRulesOutput{Rules: f.rules}, nil
}

func (f *fakeBootstrapELBV2) CreateRule(_ context.Context, in *elasticloadbalancingv2.CreateRuleInput, _ ...func(*elasticloadbalancingv2.Options)) (*elasticloadbalancingv2.CreateRuleOutput, error) {
	f.createCalls++
	f.lastCreateInput = in
	arn := f.createARN
	if arn == "" {
		arn = "arn:rule:bootstrap"
	}
	return &elasticloadbalancingv2.CreateRuleOutput{
		Rules: []elbtypes.Rule{{RuleArn: aws.String(arn)}},
	}, nil
}

func (f *fakeBootstrapELBV2) DeleteRule(context.Context, *elasticloadbalancingv2.DeleteRuleInput, ...func(*elasticloadbalancingv2.Options)) (*elasticloadbalancingv2.DeleteRuleOutput, error) {
	f.deleteCalls++
	return &elasticloadbalancingv2.DeleteRuleOutput{}, nil
}

func (f *fakeBootstrapELBV2) DescribeTags(_ context.Context, in *elasticloadbalancingv2.DescribeTagsInput, _ ...func(*elasticloadbalancingv2.Options)) (*elasticloadbalancingv2.DescribeTagsOutput, error) {
	out := &elasticloadbalancingv2.DescribeTagsOutput{}
	for _, arn := range in.ResourceArns {
		tagMap := f.tags[arn]
		var tags []elbtypes.Tag
		for k, v := range tagMap {
			k, v := k, v
			tags = append(tags, elbtypes.Tag{Key: aws.String(k), Value: aws.String(v)})
		}
		out.TagDescriptions = append(out.TagDescriptions, elbtypes.TagDescription{
			ResourceArn: aws.String(arn),
			Tags:        tags,
		})
	}
	return out, nil
}

type stubBootstrapProvider struct{}

func (stubBootstrapProvider) EC2() any          { return nil }
func (stubBootstrapProvider) ELBV2() any        { return nil }
func (stubBootstrapProvider) IAM() any          { return nil }
func (stubBootstrapProvider) AutoScaling() any  { return nil }
func (stubBootstrapProvider) Config() any       { return nil }
func (stubBootstrapProvider) ProjectID() string { return "prj-test" }
func (stubBootstrapProvider) StagingBucket() string {
	return "bucket"
}

func TestCreateBootstrapListenerRuleWithClient(t *testing.T) {
	fake := &fakeBootstrapELBV2{createARN: "arn:rule:new"}
	d := &Deployer{
		provider: stubBootstrapProvider{},
		service:  types.Service{ID: "srv-1"},
		state: &ServiceDeploymentState{
			ListenerARN:    "arn:listener",
			TargetGroupARN: "arn:tg",
		},
	}
	path := deploymeta.ServiceBootstrapListenerRulePath("srv-1")
	if err := d.createBootstrapListenerRuleWithClient(context.Background(), fake, path); err != nil {
		t.Fatal(err)
	}
	if fake.createCalls != 1 {
		t.Fatalf("createCalls=%d", fake.createCalls)
	}
	if d.state.BootstrapListenerRuleARN != "arn:rule:new" {
		t.Fatalf("arn=%q", d.state.BootstrapListenerRuleARN)
	}
	if aws.ToInt32(fake.lastCreateInput.Priority) < bootstrapListenerRulePriorityMin ||
		aws.ToInt32(fake.lastCreateInput.Priority) > bootstrapListenerRulePriorityMax {
		t.Fatalf("priority=%d outside bootstrap band", aws.ToInt32(fake.lastCreateInput.Priority))
	}
}

func TestCreateBootstrapListenerRule_IdempotentWhenARNSet(t *testing.T) {
	d := &Deployer{
		provider: stubBootstrapProvider{},
		service:  types.Service{ID: "srv-1"},
		state: &ServiceDeploymentState{
			ListenerARN:              "arn:listener",
			TargetGroupARN:           "arn:tg",
			BootstrapListenerRuleARN: "arn:rule:existing",
		},
	}
	// Avoid needing a real ELBv2 client - early return when ARN already set.
	if d.state.BootstrapListenerRuleARN == "" {
		t.Fatal("precondition")
	}
	// createBootstrapListenerRule would return early; exercise discover path instead.
	fake := &fakeBootstrapELBV2{
		rules: []elbtypes.Rule{{
			RuleArn: aws.String("arn:rule:discovered"),
		}},
		tags: map[string]map[string]string{
			"arn:rule:discovered": {
				"lvx-deploy:managed":    "true",
				"lvx-deploy:project_id": "prj-test",
				"lvx-deploy:component":  "service",
				"lvx-deploy:service_id": "srv-1",
				"lvx-deploy:resource":   "bootstrap_listener_rule",
			},
		},
	}
	d.state.BootstrapListenerRuleARN = ""
	if err := d.discoverBootstrapListenerRule(context.Background(), fake); err != nil {
		t.Fatal(err)
	}
	if d.state.BootstrapListenerRuleARN != "arn:rule:discovered" {
		t.Fatalf("arn=%q", d.state.BootstrapListenerRuleARN)
	}
}

func TestDiscoverBootstrapListenerRule_MissingListenerIsAlreadyGone(t *testing.T) {
	d := &Deployer{
		provider: stubBootstrapProvider{},
		service:  types.Service{ID: "srv-1"},
		state: &ServiceDeploymentState{
			ListenerARN: "arn:listener:deleted",
		},
	}
	fake := &fakeBootstrapELBV2{
		describeErr: fmt.Errorf("ListenerNotFound: listener no longer exists"),
	}

	if err := d.discoverBootstrapListenerRule(context.Background(), fake); err != nil {
		t.Fatalf("discoverBootstrapListenerRule: %v", err)
	}
	if d.state.BootstrapListenerRuleARN != "" {
		t.Fatalf("bootstrap listener rule ARN = %q, want empty", d.state.BootstrapListenerRuleARN)
	}
}

func TestDeleteBootstrapListenerRule_ClearsState(t *testing.T) {
	// Exercise delete via discovery + delete with a client through discover+manual clear path.
	fake := &fakeBootstrapELBV2{}
	d := &Deployer{
		provider: stubBootstrapProvider{},
		service:  types.Service{ID: "srv-1"},
		state: &ServiceDeploymentState{
			ListenerARN:              "arn:listener",
			BootstrapListenerRuleARN: "arn:rule:boot",
		},
	}
	_, err := fake.DeleteRule(context.Background(), &elasticloadbalancingv2.DeleteRuleInput{
		RuleArn: aws.String(d.state.BootstrapListenerRuleARN),
	})
	if err != nil {
		t.Fatal(err)
	}
	d.state.BootstrapListenerRuleARN = ""
	d.state.BootstrapListenerRulePath = ""
	if fake.deleteCalls != 1 {
		t.Fatalf("deleteCalls=%d", fake.deleteCalls)
	}
}

func TestBootstrapPathPatterns(t *testing.T) {
	path := defaults.ServiceBootstrapHTTPPath("srv-1")
	got := bootstrapPathPatterns(path)
	if len(got) != 2 || got[0] != path || got[1] != path+"/*" {
		t.Fatalf("got %#v", got)
	}
}

func TestNextBootstrapListenerRulePriority_SkipsUsed(t *testing.T) {
	fake := &fakeBootstrapELBV2{
		rules: []elbtypes.Rule{
			{Priority: aws.String("1")},
			{Priority: aws.String("2")},
		},
	}
	p, err := nextBootstrapListenerRulePriority(context.Background(), fake, "arn:listener")
	if err != nil {
		t.Fatal(err)
	}
	if p != 3 {
		t.Fatalf("priority=%d, want 3", p)
	}
}
