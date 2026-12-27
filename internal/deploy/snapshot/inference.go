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

package snapshot

import (
	"lvx-deploy/internal/planner"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/state"
)

// InfersCompletion reports whether Order of Operations may show [✓]
// from journal steps or StepDone. When false, marks are preview-only (•),
// except journal step failures for the listed keys still show [✗].
//
// Verbose plan substeps follow these rules:
//   - New plan intent (UPDATE, ROTATE, STAGING) never infers from settled AWS/state.
//   - Resume inference requires the state journal operation to match the planned action.
//   - Compact success journals with matching (or omitted) operation infer step/resource marks.
//   - Network foundation repair infers from deployed state (substep list is filtered separately).
func InfersCompletion(op planner.Operation, diff *planner.DiffResult, journal *state.AWSDeployJournal) bool {
	if diff == nil {
		return false
	}
	if op.Action == common.ActionRotate || op.Action == common.ActionStaging || op.Action == common.ActionUpdate {
		return false
	}
	if op.ComponentType == common.ComponentKindNetwork &&
		op.Action == common.ActionRepair &&
		op.ComponentID == planner.NetworkFoundationRepairComponentID {
		return true
	}

	if journal == nil {
		return false
	}
	if len(journal.Steps) > 0 && op.Action == "" {
		return true
	}
	if !journalMatchesPlanAction(journal, op.Action) {
		return false
	}
	if journalResumeActionable(journal) {
		return true
	}
	return journal.Status == state.StatusSuccess
}

func journalMatchesPlanAction(journal *state.AWSDeployJournal, action common.Action) bool {
	wantOp, ok := journalOperationForPlanAction(action)
	if !ok || journal == nil {
		return false
	}
	if journal.Operation == wantOp {
		return true
	}
	// Compact journals may omit operation; only align with create (most common case).
	return journal.Operation == "" && action == common.ActionCreate
}

func journalOperationForPlanAction(action common.Action) (state.Operation, bool) {
	switch action {
	case common.ActionCreate:
		return state.OperationCreate, true
	case common.ActionDelete:
		return state.OperationDelete, true
	case common.ActionRotate:
		return state.OperationRotate, true
	case common.ActionRepair:
		return state.OperationRepair, true
	default:
		return "", false
	}
}
