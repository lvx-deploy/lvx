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

package plan

import (
	"lvx-deploy/internal/deploy/snapshot"
	"lvx-deploy/internal/planner"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
)

func filterPendingServiceSubsteps(op planner.Operation, diff *planner.DiffResult, substeps []OperationSubstep) []OperationSubstep {
	if diff == nil || op.ComponentType != common.ComponentKindService || op.Action != common.ActionUpdate {
		return substeps
	}
	svc := snapshot.MergeService(diff.Plan, diff.State, op.ComponentID)
	if svc == nil {
		return substeps
	}

	var pending []OperationSubstep
	for _, substep := range substeps {
		if substep.Key == "" {
			pending = append(pending, substep)
			continue
		}
		if snapshot.ServiceUpdatePending(substep.Key, svc, diff.Plan) {
			display := substep.Display
			if label, ok := types.ServiceStepUpdateDisplayName[substep.Key]; ok && label != "" {
				display = label
			}
			pending = append(pending, OperationSubstep{Key: substep.Key, Display: display})
		}
	}
	return pending
}
