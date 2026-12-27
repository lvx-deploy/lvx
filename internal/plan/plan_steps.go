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
	"lvx-deploy/internal/clioutput"
	"lvx-deploy/internal/deploy/snapshot"
	"lvx-deploy/internal/planner"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
)

// PlanStep is a single verbose plan substep (journal-aligned). Mark is resolved in
// attachPlanStepMarks; render uses clioutput.PlanStepMark only.
type PlanStep struct {
	Display string
	Key     string
	Mark    clioutput.CheckboxKind
}

// PlanStepsOptions configures PlanStepsForOperation.
type PlanStepsOptions struct {
	Diff    *planner.DiffResult
	Verbose bool
}

// PlanStepsForOperation returns verbose plan substeps for an execution-plan operation.
// Steps mirror deploy/dry-run journal order (SubstepsForOperation). (ℹ) guidance belongs
// in Formatter.generateNotes (PlanInfoNotes after Result and warnings), not here.
func PlanStepsForOperation(op planner.Operation, opts PlanStepsOptions) []PlanStep {
	substeps := SubstepsForOperation(op, SubstepsOptions{
		Diff:    opts.Diff,
		Verbose: opts.Verbose,
	})

	steps := planStepsFromSubsteps(substeps)
	attachPlanStepMarks(op, opts.Diff, steps)
	return steps
}

func planStepsFromSubsteps(substeps []OperationSubstep) []PlanStep {
	steps := make([]PlanStep, len(substeps))
	for i, s := range substeps {
		steps[i] = PlanStep{Display: s.Display, Key: s.Key}
	}
	return steps
}

func filterPendingNetworkSubsteps(op planner.Operation, diff *planner.DiffResult, substeps []OperationSubstep) []OperationSubstep {
	if diff == nil || op.ComponentType != common.ComponentKindNetwork {
		return substeps
	}
	filter := op.Action == common.ActionUpdate
	if op.Action == common.ActionRepair && op.ComponentID == planner.NetworkFoundationRepairComponentID {
		filter = snapshot.FoundationZoneExpansionRepair(op, diff)
	}
	if !filter {
		return substeps
	}

	target, ok := op.Component.(*types.Network)
	if !ok {
		return substeps
	}

	stateNetwork := diff.State.Network
	var pending []OperationSubstep
	for _, substep := range substeps {
		if substep.Key == "" {
			pending = append(pending, substep)
			continue
		}
		if !snapshot.NetworkStepDone(substep.Key, target, stateNetwork) {
			pending = append(pending, substep)
		}
	}
	return pending
}
