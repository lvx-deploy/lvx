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
	"fmt"

	"lvx-deploy/internal/defaults"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

// SetEdgeWAFOutcome describes the result of enabling or disabling edge WAF.
type SetEdgeWAFOutcome int

const (
	SetEdgeWAFUnchanged SetEdgeWAFOutcome = iota
	SetEdgeWAFUpdated
	SetEdgeWAFBlockedNoEdge
)

// SetEdgeWAFResult summarizes SetEdgeWAFEnable / SetEdgeWAFDisable.
type SetEdgeWAFResult struct {
	Outcome SetEdgeWAFOutcome
}

func markEdgeWAFPlanUpdate(planProj *plan.Project, stateProj state.Project) {
	if !planProj.Network.Edge.Enabled {
		return
	}
	if EdgeDeployed(stateProj) && planProj.Network.Edge.OnDeploy != common.ActionDelete {
		planProj.Network.Edge.OnDeploy = common.ActionUpdate
	} else if !EdgeDeployed(stateProj) && planProj.Network.Edge.OnDeploy == "" {
		planProj.Network.Edge.OnDeploy = common.ActionCreate
	}
}

// SetEdgeWAFEnable turns on LVX-managed WAF in the plan.
func SetEdgeWAFEnable(planProj plan.Project, stateProj state.Project, rateLimitPerFiveMin int, policies ...string) (plan.Project, SetEdgeWAFResult, error) {
	if !planProj.Network.Edge.Enabled {
		return planProj, SetEdgeWAFResult{Outcome: SetEdgeWAFBlockedNoEdge}, fmt.Errorf("network edge must be enabled before enabling WAF (run `lvx network edge add`)")
	}
	if rateLimitPerFiveMin < 1 {
		rateLimitPerFiveMin = defaults.DefaultEdgeWAFRateLimitPerFiveMin
	}
	policy := planProj.Network.Edge.WAF.ChatBodySizePolicy
	if len(policies) > 0 && policies[0] != "" {
		policy = policies[0]
	}
	if err := plan.ValidateWAFChatBodySizePolicy(policy); err != nil {
		return planProj, SetEdgeWAFResult{}, err
	}
	if planProj.Network.Edge.WAF.Enabled && planProj.Network.Edge.WAF.ChatBodySizePolicy == policy &&
		planProj.Network.Edge.WAF.RateLimitPerFiveMin == rateLimitPerFiveMin {
		return planProj, SetEdgeWAFResult{Outcome: SetEdgeWAFUnchanged}, nil
	}
	planProj.Network.Edge.WAF.ChatBodySizePolicy = policy
	planProj.Network.Edge.WAF.Enabled = true
	planProj.Network.Edge.WAF.RateLimitPerFiveMin = rateLimitPerFiveMin
	markEdgeWAFPlanUpdate(&planProj, stateProj)
	return planProj, SetEdgeWAFResult{Outcome: SetEdgeWAFUpdated}, nil
}

// SetEdgeWAFDisable turns off LVX-managed WAF in the plan.
func SetEdgeWAFDisable(planProj plan.Project, stateProj state.Project) (plan.Project, SetEdgeWAFResult) {
	if !planProj.Network.Edge.WAF.Enabled {
		return planProj, SetEdgeWAFResult{Outcome: SetEdgeWAFUnchanged}
	}
	planProj.Network.Edge.WAF.Enabled = false
	markEdgeWAFPlanUpdate(&planProj, stateProj)
	return planProj, SetEdgeWAFResult{Outcome: SetEdgeWAFUpdated}
}
