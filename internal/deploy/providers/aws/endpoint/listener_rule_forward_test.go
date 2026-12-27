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
	"testing"

	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/state"

	"github.com/aws/aws-sdk-go-v2/aws"
	elbtypes "github.com/aws/aws-sdk-go-v2/service/elasticloadbalancingv2/types"
)

func TestForwardTargetGroupARN(t *testing.T) {
	rule := ruleWithForwardTarget("arn:rule", "arn:tg")
	if got := forwardTargetGroupARN(rule); got != "arn:tg" {
		t.Fatalf("forward TG=%q", got)
	}
	rule = elbtypes.Rule{
		Actions: []elbtypes.Action{{
			Type: elbtypes.ActionTypeEnumForward,
			ForwardConfig: &elbtypes.ForwardActionConfig{
				TargetGroups: []elbtypes.TargetGroupTuple{{
					TargetGroupArn: aws.String("arn:tg-weighted"),
				}},
			},
		}},
	}
	if got := forwardTargetGroupARN(rule); got != "arn:tg-weighted" {
		t.Fatalf("weighted forward TG=%q", got)
	}
}

func TestListenerRuleForwardsToDesiredTargetGroup(t *testing.T) {
	d := &Deployer{
		endpoint: types.Endpoint{
			State: state.Endpoint{
				AWS: &state.EndpointAWS{TargetGroupARN: "arn:tg-old"},
			},
		},
		state: &EndpointDeploymentState{
			ListenerRuleARN:            "arn:rule",
			TargetGroupARN:             "arn:tg-new",
			ObservedRuleTargetGroupARN: "arn:tg-old",
		},
	}
	if d.listenerRuleForwardsToDesiredTargetGroup() {
		t.Fatal("expected mismatch when observed TG differs from desired")
	}
	d.state.ObservedRuleTargetGroupARN = "arn:tg-new"
	if !d.listenerRuleForwardsToDesiredTargetGroup() {
		t.Fatal("expected match when observed TG equals desired")
	}
}
