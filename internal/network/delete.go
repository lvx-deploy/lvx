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

// DeleteOutcome describes the result of marking network for deletion.
type DeleteOutcome int

const (
	DeleteOutcomeNotConfigured DeleteOutcome = iota
	DeleteOutcomeAlreadyPlanned
	DeleteOutcomeBlockedActiveServices
	DeleteOutcomePlannedDelete
	DeleteOutcomeRemovedFromPlan
)

// DeleteResult summarizes a Delete operation.
type DeleteResult struct {
	Outcome              DeleteOutcome
	BlockCount           int
	StagingWorkersActive bool
}

// Delete marks network for deletion or removes it from the plan.
func Delete(planProj plan.Project, stateProj state.Project) (plan.Project, DeleteResult) {
	if !Exists(planProj) {
		return planProj, DeleteResult{Outcome: DeleteOutcomeNotConfigured}
	}
	if planProj.Network.Foundation.OnDeploy == common.ActionDelete {
		return planProj, DeleteResult{Outcome: DeleteOutcomeAlreadyPlanned}
	}

	if deployed := ServicesBlockingFoundationDelete(stateProj); len(deployed) > 0 {
		return planProj, DeleteResult{
			Outcome:    DeleteOutcomeBlockedActiveServices,
			BlockCount: len(deployed),
		}
	}

	if Deployed(stateProj) {
		planProj.Network.Foundation.OnDeploy = common.ActionDelete
		PlanEdgeDeleteIfEnabled(&planProj.Network)
		return planProj, DeleteResult{
			Outcome:              DeleteOutcomePlannedDelete,
			StagingWorkersActive: ActiveStagingWorkers(stateProj),
		}
	}

	DisableInPlan(&planProj.Network)
	return planProj, DeleteResult{Outcome: DeleteOutcomeRemovedFromPlan}
}
