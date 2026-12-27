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
	"testing"

	"lvx-deploy/internal/defaults"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

func TestSetEdgeWAFEnableMarksEdgeUpdateWhenDeployed(t *testing.T) {
	t.Parallel()

	planProj := plan.Project{
		Network: plan.Network{
			Edge: plan.NetworkEdge{
				Enabled: true,
			},
		},
	}
	stateProj := state.Project{
		Network: state.Network{
			Status: state.NetworkStatusReady,
			AWS: &state.NetworkAWS{
				Edge: state.NetworkAWSEdge{
					LoadBalancer: &state.NetworkLoadBalancer{ARN: "arn:alb"},
				},
			},
		},
	}

	updated, result, err := SetEdgeWAFEnable(planProj, stateProj, 5000)
	if err != nil {
		t.Fatal(err)
	}
	if result.Outcome != SetEdgeWAFUpdated {
		t.Fatalf("outcome = %v, want updated", result.Outcome)
	}
	if !updated.Network.Edge.WAF.Enabled {
		t.Fatal("expected WAF enabled in plan")
	}
	if updated.Network.Edge.WAF.RateLimitPerFiveMin != 5000 {
		t.Fatalf("rate = %d", updated.Network.Edge.WAF.RateLimitPerFiveMin)
	}
	if updated.Network.Edge.OnDeploy != common.ActionUpdate {
		t.Fatalf("on_deploy = %q", updated.Network.Edge.OnDeploy)
	}
}

func TestSetEdgeWAFEnableDefaultRate(t *testing.T) {
	t.Parallel()

	planProj := plan.Project{
		Network: plan.Network{
			Edge: plan.NetworkEdge{Enabled: true},
		},
	}
	updated, _, err := SetEdgeWAFEnable(planProj, state.Project{}, 0)
	if err != nil {
		t.Fatal(err)
	}
	if updated.Network.Edge.WAF.RateLimitPerFiveMin != defaults.DefaultEdgeWAFRateLimitPerFiveMin {
		t.Fatalf("rate = %d", updated.Network.Edge.WAF.RateLimitPerFiveMin)
	}
}

func TestSetEdgeWAFDisableKeepsRateLimit(t *testing.T) {
	t.Parallel()

	planProj := plan.Project{
		Network: plan.Network{
			Edge: plan.NetworkEdge{
				Enabled: true,
				WAF: plan.NetworkEdgeWAF{
					Enabled:             true,
					RateLimitPerFiveMin: 5000,
				},
			},
		},
	}
	updated, result := SetEdgeWAFDisable(planProj, state.Project{})
	if result.Outcome != SetEdgeWAFUpdated {
		t.Fatalf("outcome = %v", result.Outcome)
	}
	if updated.Network.Edge.WAF.Enabled {
		t.Fatal("expected WAF disabled")
	}
	if updated.Network.Edge.WAF.RateLimitPerFiveMin != 5000 {
		t.Fatalf("rate = %d, want preserved 5000", updated.Network.Edge.WAF.RateLimitPerFiveMin)
	}
}

func TestSetEdgeWAFEnablePolicy(t *testing.T) {
	p := plan.Project{}
	p.Network.Edge.Enabled = true
	p.Network.Edge.WAF.Enabled = true
	p.Network.Edge.WAF.RateLimitPerFiveMin = 5000
	updated, result, err := SetEdgeWAFEnable(p, state.Project{}, 5000, "count")
	if err != nil || result.Outcome != SetEdgeWAFUpdated || updated.Network.Edge.WAF.ChatBodySizePolicy != "count" {
		t.Fatalf("updated=%+v result=%+v err=%v", updated.Network.Edge.WAF, result, err)
	}
	updated, result, err = SetEdgeWAFEnable(updated, state.Project{}, 6000)
	if err != nil || result.Outcome != SetEdgeWAFUpdated || updated.Network.Edge.WAF.ChatBodySizePolicy != "count" {
		t.Fatalf("rate change lost policy: %+v %v", updated.Network.Edge.WAF, err)
	}
	updated, result, err = SetEdgeWAFEnable(updated, state.Project{}, 6000, "strict")
	if err != nil || result.Outcome != SetEdgeWAFUpdated || updated.Network.Edge.WAF.ChatBodySizePolicy != "strict" {
		t.Fatalf("rollback failed: %+v %v", updated.Network.Edge.WAF, err)
	}
	if _, _, err = SetEdgeWAFEnable(updated, state.Project{}, 6000, "invalid"); err == nil {
		t.Fatal("invalid policy accepted")
	}
}

func TestWAFPolicyPreservedAcrossDisableAndEnable(t *testing.T) {
	p := plan.Project{}
	p.Network.Edge.Enabled = true
	p.Network.Edge.WAF = plan.NetworkEdgeWAF{Enabled: true, RateLimitPerFiveMin: 5000, ChatBodySizePolicy: "count"}
	disabled, _ := SetEdgeWAFDisable(p, state.Project{})
	enabled, result, err := SetEdgeWAFEnable(disabled, state.Project{}, 5000)
	if err != nil || result.Outcome != SetEdgeWAFUpdated || enabled.Network.Edge.WAF.ChatBodySizePolicy != "count" {
		t.Fatalf("reenable: %+v %v", enabled.Network.Edge.WAF, err)
	}
	_, result, err = SetEdgeWAFEnable(enabled, state.Project{}, 5000, "count")
	if err != nil || result.Outcome != SetEdgeWAFUnchanged {
		t.Fatalf("expected no-op, got %+v %v", result, err)
	}
}
