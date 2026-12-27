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
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

// RestoreFoundationFromDelete re-enables foundation and clears on_deploy DELETE.
// Returns true when foundation was planned for deletion and restored.
func RestoreFoundationFromDelete(network *plan.Network) bool {
	if network == nil || network.Foundation.OnDeploy != common.ActionDelete {
		return false
	}
	enabled := true
	network.Foundation.Enabled = &enabled
	network.Foundation.OnDeploy = ""
	return true
}

// RestoreEdgeFromDelete re-enables edge and clears on_deploy DELETE.
// Returns true when edge was planned for deletion and restored.
func RestoreEdgeFromDelete(network *plan.Network) bool {
	if network == nil || network.Edge.OnDeploy != common.ActionDelete {
		return false
	}
	network.Edge.Enabled = true
	network.Edge.OnDeploy = ""
	return true
}

// RestoreFromDelete restores foundation planned for deletion and also restores
// edge when it was planned for deletion as part of network delete.
func RestoreFromDelete(network *plan.Network) bool {
	if !RestoreFoundationFromDelete(network) {
		return false
	}
	if network.Edge.OnDeploy == common.ActionDelete {
		RestoreEdgeFromDelete(network)
	}
	return true
}

// DisableInPlan clears foundation/edge enablement and on_deploy markers.
func DisableInPlan(network *plan.Network) {
	disabled := false
	network.Foundation.Enabled = &disabled
	network.Foundation.OnDeploy = ""
	network.Edge.Enabled = false
	network.Edge.OnDeploy = ""
}

// PlanEdgeDeleteIfEnabled disables edge in the plan and sets on_deploy DELETE only when
// edge is currently enabled. Already-disabled edge keeps on_deploy cleared.
func PlanEdgeDeleteIfEnabled(network *plan.Network) {
	if network == nil {
		return
	}
	if !network.Edge.Enabled {
		network.Edge.OnDeploy = ""
		return
	}
	network.Edge.OnDeploy = common.ActionDelete
}

// EnsureFoundationForEdgeAdd enables foundation and sets on_deploy CREATE when edge is
// being added but foundation is not yet deployed.
func EnsureFoundationForEdgeAdd(network *plan.Network, stateProj state.Project) bool {
	if Deployed(stateProj) {
		return false
	}
	if network.Foundation.OnDeploy == common.ActionDelete {
		return false
	}

	changed := false
	if !network.FoundationEnabled() {
		enabled := true
		network.Foundation.Enabled = &enabled
		changed = true
	}
	if !common.HasOnDeploy(network.Foundation.OnDeploy) {
		network.Foundation.OnDeploy = common.ActionCreate
		changed = true
	}
	return changed
}

// NATModeChange describes side effects from updating edge NAT mode.
type NATModeChange struct {
	Changed        bool
	AlreadySet     bool
	DeployedUpdate bool
	DisabledHint   bool
	SingleCrossAZ  bool
}

// ApplyEdgeNATMode updates edge egress NAT mode on the plan network.
func ApplyEdgeNATMode(network *plan.Network, stateProj state.Project, mode common.NATMode) NATModeChange {
	current := common.NATModeOrDefault(network.Edge.Egress.NAT.Mode)
	if mode == current {
		return NATModeChange{AlreadySet: true}
	}

	network.Edge.Egress.NAT.Mode = string(mode)
	result := NATModeChange{Changed: true}

	if EdgeDeployed(stateProj) {
		result.DeployedUpdate = true
		network.Edge.OnDeploy = common.ActionUpdate
	} else if !network.Edge.Enabled {
		result.DisabledHint = true
	}

	if mode == common.NATModeSingle && network.Foundation.ZoneCount > 1 {
		result.SingleCrossAZ = true
	}

	return result
}

// DisableEdge disables edge in the plan, marking DELETE when edge is deployed.
func DisableEdge(planProj plan.Project, stateProj state.Project) (plan.Project, bool) {
	if !EdgeDisableNeeded(planProj, stateProj) {
		return planProj, false
	}
	if EdgeDeployed(stateProj) {
		planProj.Network.Edge.OnDeploy = common.ActionDelete
	} else {
		planProj.Network.Edge.Enabled = false
		planProj.Network.Edge.OnDeploy = ""
	}
	return planProj, true
}
