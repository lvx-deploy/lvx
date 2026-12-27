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

package purge

import (
	"context"
	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/elasticloadbalancingv2"
	types "github.com/aws/aws-sdk-go-v2/service/elasticloadbalancingv2/types"
	"github.com/aws/aws-sdk-go-v2/service/wafv2"
	wafTypes "github.com/aws/aws-sdk-go-v2/service/wafv2/types"
	"testing"
)

type edgeDiscoveryFake struct{}

type wafAssociationFake struct{ acl string }

func (f wafAssociationFake) GetWebACLForResource(context.Context, *wafv2.GetWebACLForResourceInput, ...func(*wafv2.Options)) (*wafv2.GetWebACLForResourceOutput, error) {
	if f.acl == "" {
		return &wafv2.GetWebACLForResourceOutput{}, nil
	}
	return &wafv2.GetWebACLForResourceOutput{WebACL: &wafTypes.WebACL{ARN: aws.String(f.acl)}}, nil
}

func (edgeDiscoveryFake) DescribeLoadBalancers(_ context.Context, in *elasticloadbalancingv2.DescribeLoadBalancersInput, _ ...func(*elasticloadbalancingv2.Options)) (*elasticloadbalancingv2.DescribeLoadBalancersOutput, error) {
	if in.Marker != nil {
		return &elasticloadbalancingv2.DescribeLoadBalancersOutput{}, nil
	}
	return &elasticloadbalancingv2.DescribeLoadBalancersOutput{NextMarker: aws.String("next"), LoadBalancers: []types.LoadBalancer{{LoadBalancerArn: aws.String("lb")}}}, nil
}
func (edgeDiscoveryFake) DescribeTargetGroups(context.Context, *elasticloadbalancingv2.DescribeTargetGroupsInput, ...func(*elasticloadbalancingv2.Options)) (*elasticloadbalancingv2.DescribeTargetGroupsOutput, error) {
	return &elasticloadbalancingv2.DescribeTargetGroupsOutput{}, nil
}
func (edgeDiscoveryFake) DescribeListeners(context.Context, *elasticloadbalancingv2.DescribeListenersInput, ...func(*elasticloadbalancingv2.Options)) (*elasticloadbalancingv2.DescribeListenersOutput, error) {
	return &elasticloadbalancingv2.DescribeListenersOutput{Listeners: []types.Listener{{ListenerArn: aws.String("listener")}, {ListenerArn: aws.String("foreign")}}}, nil
}
func (edgeDiscoveryFake) DescribeRules(context.Context, *elasticloadbalancingv2.DescribeRulesInput, ...func(*elasticloadbalancingv2.Options)) (*elasticloadbalancingv2.DescribeRulesOutput, error) {
	return &elasticloadbalancingv2.DescribeRulesOutput{Rules: []types.Rule{{RuleArn: aws.String("default"), IsDefault: aws.Bool(true)}, {RuleArn: aws.String("rule"), IsDefault: aws.Bool(false)}}}, nil
}
func (edgeDiscoveryFake) DescribeTags(_ context.Context, in *elasticloadbalancingv2.DescribeTagsInput, _ ...func(*elasticloadbalancingv2.Options)) (*elasticloadbalancingv2.DescribeTagsOutput, error) {
	id := in.ResourceArns[0]
	project := "prj-test1234"
	if id == "foreign" {
		project = "prj-other123"
	}
	return &elasticloadbalancingv2.DescribeTagsOutput{TagDescriptions: []types.TagDescription{{ResourceArn: aws.String(id), Tags: []types.Tag{{Key: aws.String("lvx-deploy:managed"), Value: aws.String("true")}, {Key: aws.String("lvx-deploy:project_id"), Value: aws.String(project)}}}}}, nil
}
func TestEdgeCandidatesKeepsForeignListenerAsBlocker(t *testing.T) {
	found, err := edgeCandidates(context.Background(), "prj-test1234", edgeDiscoveryFake{}, wafAssociationFake{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"load_balancer\tlb", "listener\tlistener", "listener_rule\trule", "unclassified_edge\tforeign"} {
		if _, ok := found[key]; !ok {
			t.Errorf("missing %s", key)
		}
	}
	if len(found) != 4 {
		t.Fatalf("unexpected candidates: %v", found)
	}
}

func TestEdgeCandidatesBlocksForeignWAFAssociation(t *testing.T) {
	found, err := edgeCandidates(context.Background(), "prj-test1234", edgeDiscoveryFake{}, wafAssociationFake{acl: "foreign-acl"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := found["unclassified_waf_association\tlb -> foreign-acl"]; !ok {
		t.Fatalf("missing foreign WAF blocker: %v", found)
	}
}
