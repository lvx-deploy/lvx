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

// SetEdgeEnabledOutcome describes the result of enabling or disabling edge.
type SetEdgeEnabledOutcome int

const (
	SetEdgeEnabledUnchanged SetEdgeEnabledOutcome = iota
	SetEdgeEnabledUpdated
	SetEdgeEnabledAlreadyAdded
	SetEdgeEnabledAlreadyRemoved
	SetEdgeEnabledBlockedActiveServices
)

// SetEdgeEnabledResult summarizes a SetEdgeEnabled operation.
type SetEdgeEnabledResult struct {
	Outcome             SetEdgeEnabledOutcome
	BlockCount          int
	EdgeActivateWarning bool
	FoundationChanged   bool
}

// SetEdgeEnabled updates edge enablement on the plan network.
func SetEdgeEnabled(planProj plan.Project, stateProj state.Project, enabled bool) (plan.Project, SetEdgeEnabledResult) {
	if !enabled {
		if active := ActiveServicesBlockingEdgeDelete(planProj, stateProj); len(active) > 0 {
			return planProj, SetEdgeEnabledResult{
				Outcome:    SetEdgeEnabledBlockedActiveServices,
				BlockCount: len(active),
			}
		}
		if !EdgeDisableNeeded(planProj, stateProj) {
			return planProj, SetEdgeEnabledResult{Outcome: SetEdgeEnabledAlreadyRemoved}
		}
		updated, changed := DisableEdge(planProj, stateProj)
		if !changed {
			return planProj, SetEdgeEnabledResult{Outcome: SetEdgeEnabledAlreadyRemoved}
		}
		return updated, SetEdgeEnabledResult{Outcome: SetEdgeEnabledUpdated}
	}

	current := planProj.Network.Edge.Enabled
	foundationChanged := EnsureFoundationForEdgeAdd(&planProj.Network, stateProj)
	result := SetEdgeEnabledResult{FoundationChanged: foundationChanged}

	if enabled && !current {
		result.EdgeActivateWarning = true
	}

	if enabled == current {
		if planProj.Network.Edge.OnDeploy == common.ActionUpdate || foundationChanged {
			return planProj, SetEdgeEnabledResult{
				Outcome:             SetEdgeEnabledUpdated,
				FoundationChanged:   foundationChanged,
				EdgeActivateWarning: result.EdgeActivateWarning,
			}
		}
		return planProj, SetEdgeEnabledResult{Outcome: SetEdgeEnabledAlreadyAdded}
	}

	planProj.Network.Edge.Enabled = enabled
	if enabled && !EdgeDeployed(stateProj) {
		planProj.Network.Edge.OnDeploy = common.ActionCreate
	}
	return planProj, SetEdgeEnabledResult{
		Outcome:             SetEdgeEnabledUpdated,
		FoundationChanged:   foundationChanged,
		EdgeActivateWarning: result.EdgeActivateWarning,
	}
}

// EdgeAdd applies optional NAT mode then enables edge.
func EdgeAdd(planProj plan.Project, stateProj state.Project, natMode *common.NATMode) (plan.Project, SetEdgeEnabledResult, *NATModeChange) {
	var natChange *NATModeChange
	if natMode != nil {
		change := ApplyEdgeNATMode(&planProj.Network, stateProj, *natMode)
		natChange = &change
	}
	updated, result := SetEdgeEnabled(planProj, stateProj, true)
	return updated, result, natChange
}
