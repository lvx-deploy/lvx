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
	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/elasticloadbalancingv2"
	elbtypes "github.com/aws/aws-sdk-go-v2/service/elasticloadbalancingv2/types"
	purgecore "lvx-deploy/internal/purge"
	"testing"
)

type edgeFake struct {
	project string
	writes  int
}

func (f *edgeFake) DescribeTags(_ context.Context, in *elasticloadbalancingv2.DescribeTagsInput, _ ...func(*elasticloadbalancingv2.Options)) (*elasticloadbalancingv2.DescribeTagsOutput, error) {
	return &elasticloadbalancingv2.DescribeTagsOutput{TagDescriptions: []elbtypes.TagDescription{{ResourceArn: aws.String(in.ResourceArns[0]), Tags: []elbtypes.Tag{{Key: aws.String("lvx-deploy:managed"), Value: aws.String("true")}, {Key: aws.String("lvx-deploy:project_id"), Value: aws.String(f.project)}}}}}, nil
}
func (f *edgeFake) DeleteRule(context.Context, *elasticloadbalancingv2.DeleteRuleInput, ...func(*elasticloadbalancingv2.Options)) (*elasticloadbalancingv2.DeleteRuleOutput, error) {
	f.writes++
	return &elasticloadbalancingv2.DeleteRuleOutput{}, nil
}
func (f *edgeFake) DeleteListener(context.Context, *elasticloadbalancingv2.DeleteListenerInput, ...func(*elasticloadbalancingv2.Options)) (*elasticloadbalancingv2.DeleteListenerOutput, error) {
	f.writes++
	return &elasticloadbalancingv2.DeleteListenerOutput{}, nil
}
func (f *edgeFake) DeleteLoadBalancer(context.Context, *elasticloadbalancingv2.DeleteLoadBalancerInput, ...func(*elasticloadbalancingv2.Options)) (*elasticloadbalancingv2.DeleteLoadBalancerOutput, error) {
	f.writes++
	return &elasticloadbalancingv2.DeleteLoadBalancerOutput{}, nil
}
func (f *edgeFake) DeleteTargetGroup(context.Context, *elasticloadbalancingv2.DeleteTargetGroupInput, ...func(*elasticloadbalancingv2.Options)) (*elasticloadbalancingv2.DeleteTargetGroupOutput, error) {
	f.writes++
	return &elasticloadbalancingv2.DeleteTargetGroupOutput{}, nil
}
func TestDeleteProjectEdgeVerifiesScopeAndTags(t *testing.T) {
	scope := purgecore.Scope{AccountID: "123456789012", Region: "us-west-2", ProjectID: "prj-test1234"}
	name := "arn:aws:elasticloadbalancing:us-west-2:123456789012:loadbalancer/app/lvx/id"
	f := &edgeFake{project: "prj-other123"}
	if _, err := DeleteProjectEdge(context.Background(), f, scope, "load_balancer", name); err == nil || f.writes != 0 {
		t.Fatal("expected tag refusal")
	}
	f.project = scope.ProjectID
	if _, err := DeleteProjectEdge(context.Background(), f, scope, "listener", name); err == nil || f.writes != 0 {
		t.Fatal("expected type refusal")
	}
	pending, err := DeleteProjectEdge(context.Background(), f, scope, "load_balancer", name)
	if err != nil || !pending || f.writes != 1 {
		t.Fatalf("expected pending load balancer deletion: %v", err)
	}
}
