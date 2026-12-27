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
	"fmt"
	"strings"

	"lvx-deploy/internal/clioutput"
	"lvx-deploy/internal/deploy/snapshot"
	"lvx-deploy/internal/planner"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

const modelStagingLaunchSubstep = "Launch model staging ephemeral worker"

type modelStagingDisplayGroup struct {
	models []planner.Operation
	launch bool
}

type orderDisplayStep struct {
	single       *planner.Operation
	stagingGroup *modelStagingDisplayGroup
}

func (f *Formatter) orderDisplaySteps() []orderDisplayStep {
	return orderDisplayStepsFromOperations(f.executionOperations())
}

func orderDisplayStepsFromOperations(ops []planner.Operation) []orderDisplayStep {
	var out []orderDisplayStep
	for i := 0; i < len(ops); {
		if !isModelStagingOp(ops[i]) {
			out = append(out, orderDisplayStep{single: &ops[i]})
			i++
			continue
		}
		var models []planner.Operation
		for i < len(ops) && isModelStagingOp(ops[i]) {
			models = append(models, ops[i])
			i++
		}
		launch := false
		if i < len(ops) && isModelStagingWorkerLaunchOp(ops[i]) {
			launch = true
			i++
		}
		out = append(out, orderDisplayStep{
			stagingGroup: &modelStagingDisplayGroup{models: models, launch: launch},
		})
	}
	return out
}

func isModelStagingOp(op planner.Operation) bool {
	return op.ComponentType == common.ComponentKindModel && op.Action == common.ActionStaging
}

func isModelStagingWorkerLaunchOp(op planner.Operation) bool {
	return op.ComponentType == common.ComponentKindStagingWorker &&
		op.ComponentID == planner.ModelStagingWorkerComponentID &&
		op.Action == common.ActionStaging
}

func (f *Formatter) renderOrderDisplayStep(step orderDisplayStep, number, total int) string {
	if step.single != nil {
		op := *step.single
		op.Number = number
		op.Total = total
		return f.renderOperation(op)
	}
	if step.stagingGroup != nil {
		return f.renderModelStagingGroup(step.stagingGroup, number, total)
	}
	return ""
}

func (f *Formatter) renderModelStagingGroup(group *modelStagingDisplayGroup, number, total int) string {
	title := modelStagingGroupOperationTitle(f.diff, group.launch, group.models)
	opLine := fmt.Sprintf("%s%d/%d %s", planOpIndent, number, total, title)

	if f.modelStagingGroupPrevFailed(group.models) {
		opLine += "  " + f.sty.Warning("[prev: failed]")
	}

	var lines []string
	lines = append(lines, opLine)

	if len(group.models) > 1 {
		for _, op := range group.models {
			line := operationComponentLabel(op.ComponentID, op.ComponentName)
			if suffix := f.modelStagingRetrySuffix(op); suffix != "" {
				line += suffix
			}
			lines = append(lines, planSubstepIndent+line)
		}
	} else if len(group.models) == 1 {
		if suffix := f.modelStagingRetrySuffix(group.models[0]); suffix != "" {
			lines[0] += suffix
		}
	}

	if !f.verbose {
		return strings.Join(lines, "\n")
	}

	if group.launch {
		mark := clioutput.PlanStepMark(f.sty, clioutput.CheckboxPending)
		lines = append(lines, fmt.Sprintf("%s%s %s", planSubstepIndent, mark, modelStagingLaunchSubstep))
	}
	return strings.Join(lines, "\n")
}

func (f *Formatter) modelStagingGroupPrevFailed(models []planner.Operation) bool {
	for _, op := range models {
		j := snapshot.JournalForComponent(f.diff, op.ComponentType, op.ComponentID)
		if j != nil && (j.Status == state.StatusFailed || j.Status == state.StatusPartial) {
			return true
		}
	}
	return false
}

func (f *Formatter) modelStagingRetrySuffix(op planner.Operation) string {
	mdl, ok := op.Component.(plan.Model)
	if !ok || f.diff == nil || f.diff.State == nil {
		return ""
	}
	for _, sm := range f.diff.State.Assets.StateModels {
		if sm.ID == mdl.ID && sm.Status == state.ModelStatusError {
			return "  retry"
		}
	}
	return ""
}

func (f *Formatter) planDiffModelStagingGroupedBlockCount() int {
	if !f.entryDiffsEnabled {
		return 0
	}
	count := 0
	for _, step := range f.orderDisplaySteps() {
		if step.stagingGroup == nil || len(step.stagingGroup.models) < 2 {
			continue
		}
		for _, op := range step.stagingGroup.models {
			if f.formatPlanDiffBlock(op) != "" {
				count++
			}
		}
	}
	return count
}
