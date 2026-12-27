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

	"lvx-deploy/internal/clioutput"
	"lvx-deploy/internal/clioutput/styles"
	"lvx-deploy/internal/credentials"
	"lvx-deploy/internal/ec2quota"
	"lvx-deploy/internal/planner"
	"lvx-deploy/internal/types"
	plantypes "lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

// Formatter orchestrates the generation of the complete plan clioutput.
type Formatter struct {
	diff              *planner.DiffResult
	operations        []planner.Operation
	planFile          string
	stateFile         string
	verbose           bool
	hideDeployHint    bool
	productOnlyHeader bool
	entryDiffsEnabled bool
	omitHeader        bool
	quotaShortfalls   []ec2quota.FamilyResult
	availableTokens   credentials.AvailableTokens
	reconcileInfos    []string
	reconcileWarnings []string
	sty               *styles.Styles
}

// NewFormatter creates a new plan formatter from plan/state (local plan).
func NewFormatter(plan, state *types.Project, planFile, stateFile string, verbose bool) *Formatter {
	execPlan, _ := planner.BuildExecutionPlan(plan, state, planner.ExecutionPlanOptions{
		Mode: planner.PlanModeLocal,
	})
	return NewFormatterFromExecutionPlan(execPlan, planFile, stateFile, verbose)
}

// NewFormatterFromExecutionPlan creates a formatter from a pre-built execution plan.
func NewFormatterFromExecutionPlan(execPlan *planner.ExecutionPlan, planFile, stateFile string, verbose bool) *Formatter {
	if execPlan == nil {
		return &Formatter{
			planFile:  planFile,
			stateFile: stateFile,
			verbose:   verbose,
			sty:       styles.New(styles.DetectEnabled()),
		}
	}
	return &Formatter{
		diff:       execPlan.Diff,
		operations: execPlan.Operations,
		planFile:   planFile,
		stateFile:  stateFile,
		verbose:    verbose,
		sty:        styles.New(styles.DetectEnabled()),
	}
}

// WithHideDeployHint suppresses the "Run `lvx deploy`" hint in the clioutput.
func (f *Formatter) WithHideDeployHint() *Formatter {
	f.hideDeployHint = true
	return f
}

// WithProductOnlyHeader renders "LVX Deploy" without a "Plan" suffix (lvx deploy preview).
func (f *Formatter) WithProductOnlyHeader() *Formatter {
	f.productOnlyHeader = true
	return f
}

// WithStyles sets the style kit used for plan chrome (header, glyphs, hints).
// Prefer styles from clioutput.ConsoleFromContext when formatting from a cobra command.
func (f *Formatter) WithStyles(sty *styles.Styles) *Formatter {
	if sty != nil {
		f.sty = sty
	}
	return f
}

// WithEntryDiffs enables the Plan Diff section (YAML entry diffs before Order of Operations).
func (f *Formatter) WithEntryDiffs(enabled bool) *Formatter {
	f.entryDiffsEnabled = enabled
	return f
}

// WithOmitHeader leaves the compact header out of Format. lvx plan prints that header
// before AWS quota fetches, then writes the rest of the page.
func (f *Formatter) WithOmitHeader() *Formatter {
	f.omitHeader = true
	return f
}

// Header renders the compact command header (project, region, account).
func (f *Formatter) Header() string {
	title := "Plan"
	if f.productOnlyHeader {
		title = ""
	}
	return clioutput.CommandHeaderFromProjects(f.sty, title, f.headerPlan(), f.headerState())
}

func (f *Formatter) headerPlan() plantypes.Project {
	if f.diff == nil || f.diff.Plan == nil {
		return plantypes.Project{}
	}
	return plantypes.Project{
		Name:     f.diff.Plan.Name,
		ID:       f.diff.Plan.ID,
		Provider: f.diff.Plan.Provider,
	}
}

func (f *Formatter) headerState() state.Project {
	if f.diff == nil || f.diff.State == nil {
		return state.Project{}
	}
	return state.Project{Provider: f.diff.State.StateProvider}
}

// WithReconcileNotes attaches unchecked instance-type reconcile lines for the plan tail.
// Infos render with other (ℹ) notes; warnings render after those notes and before the command hint.
func (f *Formatter) WithReconcileNotes(infos, warnings []string) *Formatter {
	if len(infos) > 0 {
		f.reconcileInfos = append([]string(nil), infos...)
	}
	if len(warnings) > 0 {
		f.reconcileWarnings = append([]string(nil), warnings...)
	}
	return f
}

// WithQuotaShortfalls attaches On-Demand vCPU shortfalls for the Warnings section (warn-only on lvx plan).
func (f *Formatter) WithQuotaShortfalls(shortfalls []ec2quota.FamilyResult) *Formatter {
	if len(shortfalls) > 0 {
		f.quotaShortfalls = append([]ec2quota.FamilyResult(nil), shortfalls...)
	}
	return f
}

// Format generates the complete plan output string.
func (f *Formatter) Format() string {
	doc := clioutput.NewDocument(f.sty)
	if !f.omitHeader {
		doc.CommandHeader(f.Header())
	}

	if planDiff := f.formatPlanDiffSection(); planDiff != "" {
		doc.Section("Plan Diff Summary", planDiff)
	}
	doc.Section("Order of Operations", f.formatOrderOfOperations())

	n := f.pendingOperationCount()
	var label, detail string
	if n == 0 {
		label = clioutput.SuccessLine(f.sty, "NO CHANGES")
		detail = "0 operations"
	} else {
		label = clioutput.WarnLine(f.sty, "PENDING")
		if n == 1 {
			detail = "1 operation"
		} else {
			detail = fmt.Sprintf("%d operations", n)
		}
	}
	doc.Result(label, detail)

	if resume := f.formatResumeState(); resume != "" {
		doc.Section("Resume State", resume)
	}

	if notes := f.generateNotes(); len(notes) > 0 {
		doc.PlanInfoNotes(notes)
	}

	if warnings := f.formatWarningsBody(); warnings != "" {
		doc.AppendBlock(warnings)
	}

	if !f.hideDeployHint {
		if hint := f.planClosingDeployHint(); hint != "" {
			doc.ActionHint(hint)
		} else if f.hasPendingOperations() && !f.resumeEmbedsDeployHint() {
			hint := clioutput.DefaultMessageRegistry.Get(clioutput.InfoPlanApplyDeployHint).Details
			doc.ActionHint(hint)
		}
	}

	return doc.String()
}

// WithAvailableTokens attaches explicitly collected credential-presence facts.
func (f *Formatter) WithAvailableTokens(tokens credentials.AvailableTokens) *Formatter {
	f.availableTokens = tokens
	return f
}
