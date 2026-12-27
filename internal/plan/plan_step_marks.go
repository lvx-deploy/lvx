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
	"lvx-deploy/internal/types/state"
)

// attachPlanStepMarks sets Mark on each non-info substep. Marks are resolved here so
// verbose plan rendering only applies clioutput.PlanStepMark (glyphs), not journal semantics.
func attachPlanStepMarks(op planner.Operation, diff *planner.DiffResult, steps []PlanStep) {
	if len(steps) == 0 {
		return
	}
	journal := snapshot.JournalForComponent(diff, op.ComponentType, op.ComponentID)
	infer := snapshot.InfersCompletion(op, diff, journal)
	for i := range steps {
		if steps[i].Key == "" {
			continue
		}
		steps[i].Mark = planSubstepMarkKind(op, diff, journal, steps[i].Key, !infer)
	}
}

func planSubstepMarkKind(op planner.Operation, diff *planner.DiffResult, journal *state.AWSDeployJournal, key string, pendingOnly bool) clioutput.CheckboxKind {
	switch snapshot.StepStatus(op, diff, journal, key, pendingOnly) {
	case state.StatusSuccess:
		return clioutput.CheckboxSuccess
	case state.StatusFailed:
		return clioutput.CheckboxFail
	default:
		return clioutput.CheckboxPending
	}
}
