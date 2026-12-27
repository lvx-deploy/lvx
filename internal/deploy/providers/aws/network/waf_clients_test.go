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

package network

import (
	"context"
	"fmt"
	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/wafv2"
	waftypes "github.com/aws/aws-sdk-go-v2/service/wafv2/types"
	"lvx-deploy/internal/types"
	"testing"
)

type fakeNetworkWAF struct {
	EdgeWAFAPI
	scope      waftypes.Scope
	associated string
}

func (f *fakeNetworkWAF) ListWebACLs(_ context.Context, in *wafv2.ListWebACLsInput, _ ...func(*wafv2.Options)) (*wafv2.ListWebACLsOutput, error) {
	f.scope = in.Scope
	return &wafv2.ListWebACLsOutput{}, nil
}
func (*fakeNetworkWAF) CreateWebACL(context.Context, *wafv2.CreateWebACLInput, ...func(*wafv2.Options)) (*wafv2.CreateWebACLOutput, error) {
	return &wafv2.CreateWebACLOutput{Summary: &waftypes.WebACLSummary{ARN: aws.String("arn:aws:wafv2:us-west-2:123:regional/webacl/lvx/test"), LockToken: aws.String("lock")}}, nil
}
func (*fakeNetworkWAF) GetWebACLForResource(context.Context, *wafv2.GetWebACLForResourceInput, ...func(*wafv2.Options)) (*wafv2.GetWebACLForResourceOutput, error) {
	return &wafv2.GetWebACLForResourceOutput{}, nil
}
func (f *fakeNetworkWAF) AssociateWebACL(_ context.Context, in *wafv2.AssociateWebACLInput, _ ...func(*wafv2.Options)) (*wafv2.AssociateWebACLOutput, error) {
	f.associated = aws.ToString(in.ResourceArn)
	return &wafv2.AssociateWebACLOutput{}, nil
}

func TestWAFReconcileUsesInjectedRegionalClient(t *testing.T) {
	fake := &fakeNetworkWAF{}
	provider := &networkRegionProvider{region: "us-west-2"}
	network := types.Network{}
	network.Plan.Edge.Enabled = true
	network.Plan.Edge.WAF.Enabled = true
	d := NewDeployer(provider, network, func(region string) (Clients, error) {
		if region != "us-west-2" {
			t.Fatalf("region=%q", region)
		}
		return Clients{WAF: fake}, nil
	})
	d.state.LoadBalancerArn = "arn:alb"
	if err := d.reconcileEdgeWAF(context.Background()); err != nil {
		t.Fatal(err)
	}
	if fake.scope != waftypes.ScopeRegional || fake.associated != "arn:alb" || !d.state.EdgeWAFAssociated || d.state.WebACLArn == "" {
		t.Fatalf("fake=%+v state=%+v", fake, d.state)
	}
}

type updatingWAF struct {
	EdgeWAFAPI
	rules        []waftypes.Rule
	fail         bool
	updates      int
	associations int
}

const testWAFARN = "arn:aws:wafv2:us-west-2:123:regional/webacl/lvx/test"

func (f *updatingWAF) GetWebACL(context.Context, *wafv2.GetWebACLInput, ...func(*wafv2.Options)) (*wafv2.GetWebACLOutput, error) {
	return &wafv2.GetWebACLOutput{WebACL: &waftypes.WebACL{ARN: aws.String(testWAFARN), Rules: f.rules}, LockToken: aws.String("lock")}, nil
}
func (f *updatingWAF) GetWebACLForResource(context.Context, *wafv2.GetWebACLForResourceInput, ...func(*wafv2.Options)) (*wafv2.GetWebACLForResourceOutput, error) {
	return &wafv2.GetWebACLForResourceOutput{WebACL: &waftypes.WebACL{ARN: aws.String(testWAFARN)}}, nil
}
func (f *updatingWAF) UpdateWebACL(_ context.Context, in *wafv2.UpdateWebACLInput, _ ...func(*wafv2.Options)) (*wafv2.UpdateWebACLOutput, error) {
	f.updates++
	if f.fail {
		return nil, fmt.Errorf("update failed")
	}
	f.rules = in.Rules
	return &wafv2.UpdateWebACLOutput{}, nil
}
func (f *updatingWAF) AssociateWebACL(context.Context, *wafv2.AssociateWebACLInput, ...func(*wafv2.Options)) (*wafv2.AssociateWebACLOutput, error) {
	f.associations++
	return &wafv2.AssociateWebACLOutput{}, nil
}

func TestWAFPolicyUpdateFailureRetryAndRollback(t *testing.T) {
	fake := &updatingWAF{rules: edgeWAFRuleSet(2000), fail: true}
	provider := &networkRegionProvider{region: "us-west-2"}
	network := types.Network{}
	network.Plan.Edge.Enabled = true
	network.Plan.Edge.WAF.Enabled = true
	network.Plan.Edge.WAF.ChatBodySizePolicy = "count"
	d := NewDeployer(provider, network, func(string) (Clients, error) { return Clients{WAF: fake}, nil })
	d.state.LoadBalancerArn = "arn:alb"
	d.state.WebACLArn = testWAFARN
	d.state.EdgeWAFChatBodySizePolicy = "strict"
	if err := d.reconcileEdgeWAF(context.Background()); err == nil {
		t.Fatal("expected update failure")
	}
	if d.state.EdgeWAFChatBodySizePolicy != "strict" || observedWAFPolicy(fake.rules) != "strict" {
		t.Fatal("failed update changed policy")
	}
	fake.fail = false
	if err := d.reconcileEdgeWAF(context.Background()); err != nil {
		t.Fatal(err)
	}
	if d.state.EdgeWAFChatBodySizePolicy != "count" || observedWAFPolicy(fake.rules) != "count" {
		t.Fatal("count update missing")
	}
	d.network.Plan.Edge.WAF.ChatBodySizePolicy = "strict"
	if err := d.reconcileEdgeWAF(context.Background()); err != nil {
		t.Fatal(err)
	}
	if d.state.EdgeWAFChatBodySizePolicy != "strict" || observedWAFPolicy(fake.rules) != "strict" {
		t.Fatal("rollback missing")
	}
	if fake.associations != 0 || fake.updates != 3 {
		t.Fatalf("updates=%d associations=%d", fake.updates, fake.associations)
	}
}
