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
)

// AddRequest configures a new network or re-enables a disabled foundation.
type AddRequest struct {
	CIDR      string
	ZoneCount int
}

// AddOutcome describes the result of adding network configuration.
type AddOutcome int

const (
	AddOutcomeCreated AddOutcome = iota
	AddOutcomeReEnabled
	AddOutcomeAlreadyConfigured
)

// AddResult summarizes an Add operation.
type AddResult struct {
	Outcome   AddOutcome
	CIDR      string
	ZoneCount int
}

// Add updates plan network configuration.
func Add(planProj plan.Project, req AddRequest) (plan.Project, AddResult) {
	if Exists(planProj) {
		if !planProj.Network.FoundationEnabled() {
			enabled := true
			planProj.Network.Foundation.Enabled = &enabled
			planProj.Network.Foundation.OnDeploy = common.ActionCreate
			return planProj, AddResult{
				Outcome:   AddOutcomeReEnabled,
				CIDR:      planProj.Network.Foundation.Cidr,
				ZoneCount: planProj.Network.Foundation.ZoneCount,
			}
		}
		return planProj, AddResult{Outcome: AddOutcomeAlreadyConfigured}
	}

	planProj.Network = plan.DefaultNetwork(req.CIDR, req.ZoneCount)
	return planProj, AddResult{
		Outcome:   AddOutcomeCreated,
		CIDR:      planProj.Network.Foundation.Cidr,
		ZoneCount: planProj.Network.Foundation.ZoneCount,
	}
}
