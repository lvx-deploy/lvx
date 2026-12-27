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

	"lvx-deploy/internal/planner"
	"lvx-deploy/internal/types/common"
)

// projectDeleteDeferredInPlan reports whether the project root is planned for
// deletion but shell teardown waits until no deployed components remain.
func (f *Formatter) projectDeleteDeferredInPlan() bool {
	if f.diff == nil || !f.diff.Project.DeletePending || f.diff.Project.ToDestroyShell {
		return false
	}
	return true
}

func projectDeleteShellOperation() planner.Operation {
	return planner.Operation{
		Action:        common.ActionDelete,
		ComponentType: common.ComponentKindProject,
		ComponentID:   planner.ProjectComponentID,
		ComponentName: "Project shell",
	}
}

func (f *Formatter) appendDeferredProjectDeletePlanDiff(blocks []string) []string {
	if !f.projectDeleteDeferredInPlan() {
		return blocks
	}
	if block := f.formatPlanDiffBlock(projectDeleteShellOperation()); block != "" {
		return append(blocks, block)
	}
	return blocks
}

func (f *Formatter) renderDeferredProjectDeleteOpLine() string {
	total := len(f.orderDisplaySteps()) + 1
	number := total
	op := projectDeleteShellOperation()
	opLine := fmt.Sprintf("%s%d/%d %s  %s",
		planOpIndent,
		number,
		total,
		operationTitle(op, f.diff),
		f.sty.Info("(after remaining components)"),
	)
	if !f.verbose {
		return opLine
	}
	steps := PlanStepsForOperation(op, PlanStepsOptions{
		Diff:    f.diff,
		Verbose: f.verbose,
	})
	return f.renderPlanSteps(opLine, steps)
}
