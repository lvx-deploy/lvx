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
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

// DeployedFoundationZoneCount returns the number of AZs recorded in network state
// (az_count when set, otherwise the count of public subnets).
func DeployedFoundationZoneCount(sn state.Network) int {
	if sn.AWS == nil {
		return 0
	}
	f := sn.AWS.Foundation
	if f.AZCount > 0 {
		return f.AZCount
	}
	count := 0
	for _, sub := range f.Subnets {
		if sub.Public && sub.ID != "" {
			count++
		}
	}
	return count
}

// PlannedFoundationZoneCount returns the effective zone count from the plan.
func PlannedFoundationZoneCount(planNet plan.Network) int {
	return plan.NetworkZoneCountOrDefault(planNet.Foundation.ZoneCount)
}

// FoundationZoneExpansionDesired reports whether the plan targets more AZs than state has deployed.
func FoundationZoneExpansionDesired(planNet plan.Network, stateNet state.Network) bool {
	if !Deployed(state.Project{Network: stateNet}) {
		return false
	}
	planned := PlannedFoundationZoneCount(planNet)
	deployed := DeployedFoundationZoneCount(stateNet)
	return planned > deployed
}

// FoundationZoneExpansionDesiredRuntime is the runtime merge view of zone expansion intent.
func FoundationZoneExpansionDesiredRuntime(planNet, stateNet *types.Network) bool {
	if planNet == nil || stateNet == nil || !types.NetworkFoundationComplete(stateNet) {
		return false
	}
	planned := planNet.Plan.FoundationZoneCount()
	if planned < 1 {
		planned = plan.DefaultNetworkZoneCount
	}
	return planned > deployedFoundationZoneCountRuntime(stateNet)
}

func deployedFoundationZoneCountRuntime(stateNet *types.Network) int {
	if stateNet == nil || stateNet.State.AWS == nil {
		return 0
	}
	f := stateNet.State.AWS.Foundation
	if f.AZCount > 0 {
		return f.AZCount
	}
	count := 0
	for _, sn := range f.Subnets {
		if sn.Public && sn.ID != "" {
			count++
		}
	}
	return count
}

// ApplyFoundationZoneExpansionIntent sets foundation (and edge when needed) on_deploy when
// the plan zone count exceeds deployed state and the operator has not already set intent.
func ApplyFoundationZoneExpansionIntent(planNet *plan.Network, stateNet state.Network) {
	if planNet == nil || !FoundationZoneExpansionDesired(*planNet, stateNet) {
		return
	}
	if !common.HasOnDeploy(planNet.Foundation.OnDeploy) {
		planNet.Foundation.OnDeploy = common.ActionUpdate
	}
	if !planNet.Edge.Enabled || !stateNet.EdgeDeployed() {
		return
	}
	if !common.HasOnDeploy(planNet.Edge.OnDeploy) {
		planNet.Edge.OnDeploy = common.ActionUpdate
	}
}
