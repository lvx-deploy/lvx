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
	"time"

	"lvx-deploy/internal/clioutput"
	"lvx-deploy/internal/deploy/snapshot"
	"lvx-deploy/internal/planner"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

const (
	planOpIndent      = "  "
	planSubstepIndent = "    " // one nest level under planOpIndent (2 + 2)
)

// formatOrderOfOperations renders the ordered execution plan.
//
// Default mode shows one line per display step (model staging queue + worker collapse to one step).
// Verbose mode expands operations with journal-aligned substeps from PlanStepsForOperation.
func (f *Formatter) formatOrderOfOperations() string {
	steps := f.orderDisplaySteps()

	if len(steps) == 0 && !f.projectDeleteDeferredInPlan() {
		return "No operations to perform"
	}

	var parts []string
	total := len(steps)
	if f.projectDeleteDeferredInPlan() {
		total++
	}
	for i, step := range steps {
		parts = append(parts, f.renderOrderDisplayStep(step, i+1, total))
	}
	if f.projectDeleteDeferredInPlan() {
		parts = append(parts, f.renderDeferredProjectDeleteOpLine())
	}

	sep := "\n"
	if f.verbose {
		sep = "\n\n"
	}
	return strings.Join(parts, sep)
}

// renderOperation formats a single operation line with optional verbose substeps.
func (f *Formatter) renderOperation(op planner.Operation) string {
	opLine := fmt.Sprintf("%s%d/%d %s", planOpIndent, op.Number, op.Total, operationTitle(op, f.diff))

	j := snapshot.JournalForComponent(f.diff, op.ComponentType, op.ComponentID)
	if j != nil && (j.Status == state.StatusFailed || j.Status == state.StatusPartial) {
		opLine += "  " + f.sty.Warning("[prev: failed]")
	}

	if img, ok := op.Component.(plan.Image); ok {
		if summary := plan.ImageDisplaySummary(img); summary != "" {
			opLine = fmt.Sprintf("%s  %s", opLine, summary)
		}
	}

	if detail := endpointServiceRetargetDetail(f.diff, op); detail != "" {
		opLine = fmt.Sprintf("%s  %s", opLine, detail)
	}

	if !f.verbose {
		return opLine
	}

	steps := PlanStepsForOperation(op, PlanStepsOptions{
		Diff:    f.diff,
		Verbose: f.verbose,
	})
	return f.renderPlanSteps(opLine, steps)
}

func (f *Formatter) renderPlanSteps(opLine string, steps []PlanStep) string {
	if len(steps) == 0 {
		return opLine
	}

	var lines []string
	if opLine != "" {
		lines = append(lines, opLine)
	}
	for _, step := range steps {
		kind := step.Mark
		if kind == 0 {
			kind = clioutput.CheckboxPending
		}
		mark := clioutput.PlanStepMark(f.sty, kind)
		lines = append(lines, fmt.Sprintf("%s%s %s", planSubstepIndent, mark, step.Display))
	}
	return strings.Join(lines, "\n")
}

// operationComponentLabel formats the component column for order-of-operations lines.
// Named components use "name (id)"; singleton planner ops show the display name only.
func operationComponentLabel(id, name string) string {
	if name == "" {
		return id
	}
	if id == "" || planner.IsSyntheticComponentID(id) {
		return name
	}
	return fmt.Sprintf("%s (%s)", name, id)
}

// stepCheckbox resolves a substep mark string for tests and nested plan renderers.
// Verbose plan rendering uses PlanStep.Mark from PlanStepsForOperation instead.
func (f *Formatter) stepCheckbox(op planner.Operation, j *state.AWSDeployJournal, key string) string {
	journal := j
	if journal == nil {
		journal = snapshot.JournalForComponent(f.diff, op.ComponentType, op.ComponentID)
	}
	infer := snapshot.InfersCompletion(op, f.diff, journal)
	kind := planSubstepMarkKind(op, f.diff, journal, key, !infer)
	return clioutput.PlanStepMark(f.sty, kind)
}

// runningWorkerNotice formats an informational notice that a staging worker is already running.
func (f *Formatter) runningWorkerNotice(worker *common.StagingWorkerSnapshot, kind string) string {
	age := ""
	if worker.LaunchedAt != nil {
		age = fmt.Sprintf(", launched %s ago", formatStagingWorkerAge(time.Since(*worker.LaunchedAt)))
	}
	msg := fmt.Sprintf("  %s staging worker (%s%s) is running", kind, worker.InstanceID, age)
	return clioutput.InfoLine(f.sty, msg)
}

func formatStagingWorkerAge(d time.Duration) string {
	if d >= time.Hour {
		return fmt.Sprintf("%dh", int(d.Hours()))
	}
	if d >= time.Minute {
		return fmt.Sprintf("%dm", int(d.Minutes()))
	}
	return fmt.Sprintf("%ds", int(d.Seconds()))
}
