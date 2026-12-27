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
	"testing"

	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/state"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/elasticloadbalancingv2"
	elbtypes "github.com/aws/aws-sdk-go-v2/service/elasticloadbalancingv2/types"
	"github.com/aws/smithy-go"
)

type fakeListenerRuleClient struct {
	rules      []elbtypes.Rule
	createErrs []error
	created    []*elasticloadbalancingv2.CreateRuleInput
	modified   []*elasticloadbalancingv2.ModifyRuleInput
	tags       map[string][]elbtypes.Tag
}

func (f *fakeListenerRuleClient) DescribeRules(_ context.Context, in *elasticloadbalancingv2.DescribeRulesInput, _ ...func(*elasticloadbalancingv2.Options)) (*elasticloadbalancingv2.DescribeRulesOutput, error) {
	if len(in.RuleArns) == 0 {
		return &elasticloadbalancingv2.DescribeRulesOutput{Rules: f.rules}, nil
	}
	var matched []elbtypes.Rule
	for _, arn := range in.RuleArns {
		for _, rule := range f.rules {
			if rule.RuleArn != nil && aws.ToString(rule.RuleArn) == arn {
				matched = append(matched, rule)
			}
		}
	}
	return &elasticloadbalancingv2.DescribeRulesOutput{Rules: matched}, nil
}

func (f *fakeListenerRuleClient) ModifyRule(_ context.Context, in *elasticloadbalancingv2.ModifyRuleInput, _ ...func(*elasticloadbalancingv2.Options)) (*elasticloadbalancingv2.ModifyRuleOutput, error) {
	f.modified = append(f.modified, in)
	return &elasticloadbalancingv2.ModifyRuleOutput{}, nil
}

func (f *fakeListenerRuleClient) CreateRule(_ context.Context, in *elasticloadbalancingv2.CreateRuleInput, _ ...func(*elasticloadbalancingv2.Options)) (*elasticloadbalancingv2.CreateRuleOutput, error) {
	f.created = append(f.created, in)
	if len(f.createErrs) > 0 {
		err := f.createErrs[0]
		f.createErrs = f.createErrs[1:]
		if err != nil {
			return nil, err
		}
	}
	arn := "arn:rule/" + aws.ToString(in.ListenerArn)
	return &elasticloadbalancingv2.CreateRuleOutput{
		Rules: []elbtypes.Rule{{RuleArn: aws.String(arn)}},
	}, nil
}

func (f *fakeListenerRuleClient) DeleteRule(context.Context, *elasticloadbalancingv2.DeleteRuleInput, ...func(*elasticloadbalancingv2.Options)) (*elasticloadbalancingv2.DeleteRuleOutput, error) {
	return &elasticloadbalancingv2.DeleteRuleOutput{}, nil
}

func (f *fakeListenerRuleClient) DescribeTags(_ context.Context, in *elasticloadbalancingv2.DescribeTagsInput, _ ...func(*elasticloadbalancingv2.Options)) (*elasticloadbalancingv2.DescribeTagsOutput, error) {
	out := make([]elbtypes.TagDescription, 0, len(in.ResourceArns))
	for _, arn := range in.ResourceArns {
		out = append(out, elbtypes.TagDescription{ResourceArn: aws.String(arn), Tags: f.tags[arn]})
	}
	return &elasticloadbalancingv2.DescribeTagsOutput{TagDescriptions: out}, nil
}

type priorityInUseError struct{}

func (priorityInUseError) Error() string                 { return "PriorityInUse" }
func (priorityInUseError) ErrorCode() string             { return "PriorityInUse" }
func (priorityInUseError) ErrorMessage() string          { return "PriorityInUse" }
func (priorityInUseError) ErrorFault() smithy.ErrorFault { return smithy.FaultClient }

type fakeEndpointProvider struct {
	acm   acmAPI
	elbv2 httpsListenerAPI
}

func (f fakeEndpointProvider) EndpointClients(string) (Clients, error) {
	return Clients{Rules: f.elbv2, HTTPS: f.elbv2, ACM: f.acm}, nil
}
func (fakeEndpointProvider) ProjectID() string { return "prj-test" }

func TestCreateListenerRule_RetriesPriorityInUse(t *testing.T) {
	client := &fakeListenerRuleClient{
		createErrs: []error{priorityInUseError{}, nil},
	}
	d := &Deployer{
		provider: fakeEndpointProvider{},
		endpoint: types.Endpoint{ID: "ept-1", Plan: types.EndpointConfig{PathPrefix: "/embeddings"}},
		service:  types.Service{ID: "srv-1"},
		state: &EndpointDeploymentState{
			ListenerARN:    "arn:listener",
			TargetGroupARN: "arn:tg",
			PathPrefix:     "/embeddings",
		},
	}

	if err := d.createListenerRuleWithClient(context.Background(), client); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if d.state.ListenerRuleARN == "" {
		t.Fatal("expected listener rule ARN")
	}
	if len(client.created) != 2 {
		t.Fatalf("created calls=%d, want 2", len(client.created))
	}
}

func TestCreateListenerRule_HostHeaderForCustomHostname(t *testing.T) {
	client := &fakeListenerRuleClient{}
	d := &Deployer{
		provider: fakeEndpointProvider{},
		endpoint: types.Endpoint{ID: "ept-1", Plan: types.EndpointConfig{Hostname: "api.example.com", PathPrefix: "/v1"}},
		service:  types.Service{ID: "srv-1"},
		state: &EndpointDeploymentState{
			ListenerARN:      "arn:https",
			ListenerHTTPSARN: "arn:https",
			TargetGroupARN:   "arn:tg",
			PathPrefix:       "/v1",
			Hostname:         "api.example.com",
		},
	}
	if err := d.createListenerRuleWithClient(context.Background(), client); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(client.created) != 1 {
		t.Fatalf("created=%d", len(client.created))
	}
	conds := client.created[0].Conditions
	foundHost := false
	for _, c := range conds {
		if aws.ToString(c.Field) == "host-header" {
			foundHost = true
			if c.HostHeaderConfig == nil || len(c.HostHeaderConfig.Values) != 1 || c.HostHeaderConfig.Values[0] != "api.example.com" {
				t.Fatalf("host condition=%+v", c.HostHeaderConfig)
			}
		}
	}
	if !foundHost {
		t.Fatal("expected host-header condition")
	}
}

func ruleWithForwardTarget(ruleARN, tgARN string) elbtypes.Rule {
	return elbtypes.Rule{
		RuleArn: aws.String(ruleARN),
		Actions: []elbtypes.Action{{
			Type:           elbtypes.ActionTypeEnumForward,
			TargetGroupArn: aws.String(tgARN),
		}},
	}
}

func TestCreateListenerRule_IdempotentWhenARNPresent(t *testing.T) {
	client := &fakeListenerRuleClient{
		rules: []elbtypes.Rule{ruleWithForwardTarget("arn:existing", "arn:tg")},
	}
	const listenerARN = "arn:listener"
	const albDNS = "alb.example.com"
	d := &Deployer{
		provider:   fakeEndpointProvider{},
		networkRef: networkFixture(listenerARN, albDNS),
		endpoint: types.Endpoint{
			ID: "ept-1",
			State: state.Endpoint{
				AWS: &state.EndpointAWS{
					ListenerARN:     listenerARN,
					ListenerRuleARN: "arn:existing",
					TargetHostname:  albDNS,
					URL:             "http://" + albDNS,
				},
			},
		},
		state: &EndpointDeploymentState{
			ListenerARN:     listenerARN,
			TargetGroupARN:  "arn:tg",
			ListenerRuleARN: "arn:existing",
			PathPrefix:      "/",
			LoadBalancerDNS: albDNS,
		},
	}
	if err := d.createListenerRuleWithClient(context.Background(), client); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(client.created) != 0 {
		t.Fatalf("expected no CreateRule calls when ARN already set")
	}
	if len(client.modified) != 0 {
		t.Fatalf("expected no ModifyRule calls when target group matches")
	}
}

func TestRetargetListenerRule_ModifyRuleOnServiceRetarget(t *testing.T) {
	const ruleARN = "arn:existing"
	const tgOld = "arn:tg-old"
	const tgNew = "arn:tg-new"
	client := &fakeListenerRuleClient{
		rules: []elbtypes.Rule{ruleWithForwardTarget(ruleARN, tgOld)},
	}
	const listenerARN = "arn:listener"
	const albDNS = "alb.example.com"
	d := &Deployer{
		provider:   fakeEndpointProvider{},
		networkRef: networkFixture(listenerARN, albDNS),
		endpoint: types.Endpoint{
			ID: "ept-1",
			State: state.Endpoint{
				AWS: &state.EndpointAWS{
					ListenerARN:     listenerARN,
					ListenerRuleARN: ruleARN,
					TargetGroupARN:  tgOld,
					TargetHostname:  albDNS,
					URL:             "http://" + albDNS,
				},
			},
		},
		state: &EndpointDeploymentState{
			ListenerARN:     listenerARN,
			TargetGroupARN:  tgNew,
			ListenerRuleARN: ruleARN,
			PathPrefix:      "/",
			LoadBalancerDNS: albDNS,
		},
	}
	if err := d.retargetListenerRuleWithClient(context.Background(), client); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(client.modified) != 1 {
		t.Fatalf("ModifyRule calls=%d, want 1", len(client.modified))
	}
	if got := aws.ToString(client.modified[0].Actions[0].TargetGroupArn); got != tgNew {
		t.Fatalf("modified TG=%q, want %q", got, tgNew)
	}
	if len(client.created) != 0 {
		t.Fatalf("expected no CreateRule on retarget")
	}
}

func TestCreateListenerRule_RecreatesWhenRuleOnStaleListener(t *testing.T) {
	client := &fakeListenerRuleClient{}
	d := &Deployer{
		provider:   fakeEndpointProvider{},
		networkRef: networkFixture(testListenerNew, testALBNewDNS),
		endpoint:   staleHTTPEndpointFixture(),
		state: &EndpointDeploymentState{
			ListenerARN:     testListenerNew,
			TargetGroupARN:  "arn:tg",
			ListenerRuleARN: testRuleOld,
			PathPrefix:      "/",
			LoadBalancerDNS: testALBNewDNS,
		},
	}
	if err := d.createListenerRuleWithClient(context.Background(), client); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(client.created) != 1 {
		t.Fatalf("expected CreateRule once for stale rule, got %d", len(client.created))
	}
	if d.state.ListenerRuleARN == testRuleOld {
		t.Fatal("expected new listener rule ARN after recreate")
	}
}

var _ error = priorityInUseError{}
var _ smithy.APIError = priorityInUseError{}

func TestIsPriorityInUseError(t *testing.T) {
	if !isPriorityInUseError(priorityInUseError{}) {
		t.Fatal("expected PriorityInUse detection")
	}
	if isPriorityInUseError(errors.New("other")) {
		t.Fatal("did not expect other errors to match")
	}
}
