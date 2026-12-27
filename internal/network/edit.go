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

// EditRequest holds optional network plan updates.
type EditRequest struct {
	CIDR        *string
	ZoneCount   *int
	EdgeEnabled *bool
	NATMode     *common.NATMode
}

// EditBlockReason reports why an edit cannot proceed.
type EditBlockReason int

const (
	EditOK EditBlockReason = iota
	EditNotConfigured
	EditImmutableCIDR
	EditZoneCountDecrease
	EditZoneCountNotIncreased
	EditEdgeBlockedActiveServices
	EditEdgeAlreadyRemoved
)

// EditResult summarizes an Edit operation.
type EditResult struct {
	Changed             bool
	BlockReason         EditBlockReason
	BlockCount          int
	EdgeActivateWarning bool
	ZoneCountEdgeUpdate bool
	NATChange           *NATModeChange
}

// Edit applies network plan updates.
func Edit(planProj plan.Project, stateProj state.Project, req EditRequest) (plan.Project, EditResult) {
	if !Exists(planProj) {
		return planProj, EditResult{BlockReason: EditNotConfigured}
	}

	deployed := Deployed(stateProj)

	if deployed && req.CIDR != nil {
		return planProj, EditResult{BlockReason: EditImmutableCIDR}
	}

	if deployed && req.ZoneCount != nil {
		newCount := plan.NetworkZoneCountOrDefault(*req.ZoneCount)
		deployedCount := DeployedFoundationZoneCount(stateProj.Network)
		if newCount < deployedCount {
			return planProj, EditResult{BlockReason: EditZoneCountDecrease}
		}
		if newCount <= deployedCount {
			return planProj, EditResult{BlockReason: EditZoneCountNotIncreased}
		}
	}

	result := EditResult{}
	changed := false

	if req.EdgeEnabled != nil {
		currentEnabled := planProj.Network.Edge.Enabled
		if !*req.EdgeEnabled {
			if active := ActiveServicesBlockingEdgeDelete(planProj, stateProj); len(active) > 0 {
				return planProj, EditResult{
					BlockReason: EditEdgeBlockedActiveServices,
					BlockCount:  len(active),
				}
			}
			if !EdgeDisableNeeded(planProj, stateProj) {
				return planProj, EditResult{BlockReason: EditEdgeAlreadyRemoved}
			}
			if EdgeDeployed(stateProj) {
				planProj.Network.Edge.OnDeploy = common.ActionDelete
			} else {
				planProj.Network.Edge.Enabled = false
			}
			changed = true
		} else {
			if !currentEnabled {
				result.EdgeActivateWarning = true
			}
			if *req.EdgeEnabled != currentEnabled {
				planProj.Network.Edge.Enabled = *req.EdgeEnabled
				changed = true
			}
		}
	}

	if req.CIDR != nil {
		planProj.Network.Foundation.Cidr = *req.CIDR
		changed = true
	}
	if req.ZoneCount != nil {
		planProj.Network.Foundation.ZoneCount = plan.NetworkZoneCountOrDefault(*req.ZoneCount)
		changed = true
		if deployed && EdgeDeployed(stateProj) && planProj.Network.Edge.Enabled {
			planProj.Network.Edge.OnDeploy = common.ActionUpdate
			result.ZoneCountEdgeUpdate = true
		}
	}

	if req.NATMode != nil {
		natChange := ApplyEdgeNATMode(&planProj.Network, stateProj, *req.NATMode)
		if natChange.AlreadySet {
			result.NATChange = &natChange
		} else if natChange.Changed {
			changed = true
			result.NATChange = &natChange
		}
	}

	if !changed {
		return planProj, result
	}

	if req.CIDR != nil || req.ZoneCount != nil {
		planProj.Network.Foundation.OnDeploy = common.ActionUpdate
	}

	result.Changed = true
	return planProj, result
}
