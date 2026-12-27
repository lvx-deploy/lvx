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

package clioutput

import (
	"strings"

	"lvx-deploy/internal/clioutput/styles"
)

// PlanEntryDiffOptions configures plan-entry YAML diffs after add/edit/delete.
type PlanEntryDiffOptions struct {
	ServiceIDLabel func(serviceID string) string
	// DurablePlanFileShape omits ephemeral on_deploy lines and shows post-deploy durable
	// plan shape (lvx plan Plan Diff). Post-mutation CLI output leaves this false so
	// diffs reflect what was just written to lvx-plan.yaml, including on_deploy intent.
	DurablePlanFileShape bool
}

// PlanEntryDiffOption configures FormatPlanEntryChange / PresentSuccessPlanEntryChange.
type PlanEntryDiffOption func(*PlanEntryDiffOptions)

// WithServiceIDLabel enriches service_id ~ lines with human-readable service refs.
func WithServiceIDLabel(fn func(serviceID string) string) PlanEntryDiffOption {
	return func(o *PlanEntryDiffOptions) {
		o.ServiceIDLabel = fn
	}
}

// WithDurablePlanFileShape configures diffs for lvx plan review: hide on_deploy intent
// and show durable field adds/removes/changes as they will exist after deploy completes.
func WithDurablePlanFileShape() PlanEntryDiffOption {
	return func(o *PlanEntryDiffOptions) {
		o.DurablePlanFileShape = true
	}
}

func mergePlanEntryDiffOptions(opts []PlanEntryDiffOption) PlanEntryDiffOptions {
	var merged PlanEntryDiffOptions
	for _, apply := range opts {
		if apply != nil {
			apply(&merged)
		}
	}
	return merged
}

// FormatPlanEntryChange renders a plan component entry as a styled before/after
// diff for post-mutation CLI output. before and after are plan entry values (e.g.
// plan.Model); nil before means an add, nil after means a remove.
// PresentPlanEntryChange writes a styled plan-entry diff as one block when before and/or
// after differ. Either value may be nil for add/remove-only previews.
func PresentPlanEntryChange(p Presenter, before, after any, opts ...PlanEntryDiffOption) {
	diff, err := formatPlanEntryChangeText(p, before, after, opts...)
	if err != nil || diff == "" {
		return
	}
	_ = PresentBlock(p, diff)
}

// PresentSuccessPlanEntryChange prints a success catalog message, then the plan-entry diff
// as its own block.
func PresentSuccessPlanEntryChange(p Presenter, msg Message, before, after any, opts ...PlanEntryDiffOption) {
	diff, err := formatPlanEntryChangeText(p, before, after, opts...)
	if err != nil {
		return
	}
	_ = p.Message(msg)
	if diff != "" {
		_ = PresentBlock(p, diff)
	}
}

func formatPlanEntryChangeText(p Presenter, before, after any, opts ...PlanEntryDiffOption) (string, error) {
	sty := styles.New(styles.DetectEnabled())
	if sp, ok := p.(interface{ Styles() *styles.Styles }); ok {
		sty = sp.Styles()
	}
	return FormatPlanEntryChange(sty, before, after, opts...)
}

func FormatPlanEntryChange(sty *styles.Styles, before, after any, opts ...PlanEntryDiffOption) (string, error) {
	beforeYAML, err := marshalPlanEntry(before)
	if err != nil {
		return "", err
	}
	afterYAML, err := marshalPlanEntry(after)
	if err != nil {
		return "", err
	}
	diffOpts := mergePlanEntryDiffOptions(opts)
	if diffOpts.DurablePlanFileShape {
		beforeYAML, afterYAML = normalizePlanEntryYAMLForDiff(beforeYAML, afterYAML)
	}
	return formatPlanEntryYAMLDiff(sty, diffOpts, beforeYAML, afterYAML), nil
}

func formatPlanEntryYAMLDiff(sty *styles.Styles, diffOpts PlanEntryDiffOptions, beforeYAML, afterYAML []byte) string {
	beforeLines := splitYAMLLines(beforeYAML)
	afterLines := splitYAMLLines(afterYAML)

	if len(beforeLines) == 0 && len(afterLines) == 0 {
		return ""
	}

	var b strings.Builder
	if len(beforeLines) == 0 {
		for _, line := range afterLines {
			b.WriteString(formatPlanDiffAddedLine(sty, line))
			b.WriteByte('\n')
		}
		return strings.TrimSuffix(b.String(), "\n") + "\n"
	}
	if len(afterLines) == 0 {
		for _, line := range beforeLines {
			b.WriteString(formatPlanDiffRemovedLine(sty, line))
			b.WriteByte('\n')
		}
		return strings.TrimSuffix(b.String(), "\n") + "\n"
	}

	for _, chunk := range diffYAMLLines(beforeLines, afterLines) {
		switch chunk.kind {
		case planDiffEqual:
			b.WriteString(formatPlanDiffContextLine(sty, chunk.before))
		case planDiffAdd:
			b.WriteString(formatPlanDiffAddedLine(sty, chunk.after))
		case planDiffDel:
			b.WriteString(formatPlanDiffRemovedLine(sty, chunk.before))
		case planDiffChange:
			b.WriteString(formatPlanDiffChangedLine(sty, diffOpts, chunk))
		}
		b.WriteByte('\n')
	}
	return strings.TrimSuffix(b.String(), "\n") + "\n"
}

func formatPlanDiffAddedLine(sty *styles.Styles, yamlLine string) string {
	return planDiffMarker(sty, '+') + yamlLine
}

func formatPlanDiffRemovedLine(sty *styles.Styles, yamlLine string) string {
	return planDiffMarker(sty, '-') + sty.Muted(yamlLine)
}

func formatPlanDiffContextLine(sty *styles.Styles, yamlLine string) string {
	return planDiffMarker(sty, ' ') + sty.Muted(yamlLine)
}

func formatPlanDiffChangedLine(sty *styles.Styles, diffOpts PlanEntryDiffOptions, change planLineDiff) string {
	before := strings.TrimSpace(change.before[change.beforeValueAt:])
	after := strings.TrimSpace(change.after[change.afterValueAt:])
	if change.key == "service_id" && diffOpts.ServiceIDLabel != nil {
		before = diffOpts.ServiceIDLabel(before)
		after = diffOpts.ServiceIDLabel(after)
	}
	field := strings.TrimRight(change.after[:change.afterValueAt], " ")
	return planDiffMarker(sty, '~') + field + " " + sty.Muted(before+" -> ") + after
}

func planDiffMarker(sty *styles.Styles, kind byte) string {
	switch kind {
	case '+':
		return sty.Success("+") + " "
	case '-':
		return sty.Error("-") + " "
	case '~':
		return sty.Warning("~") + " "
	default:
		return "  "
	}
}

// DiffHasChanges reports whether formatted plan entry diff text includes added,
// removed, or changed lines. Context-only output (unchanged entry) returns false.
// Check the marker column in FormatPlanEntryChange output before any display
// indentation is added. Whitespace in that column marks unchanged YAML.
func DiffHasChanges(formatted string) bool {
	for _, line := range strings.Split(formatted, "\n") {
		if i := skipANSI(line); i < len(line) {
			switch line[i] {
			case planDiffAdd, planDiffDel, planDiffChange:
				return true
			}
		}
	}
	return false
}

func skipANSI(s string) int {
	i := 0
	for i < len(s) {
		if s[i] != '\x1b' || i+1 >= len(s) || s[i+1] != '[' {
			break
		}
		j := i + 2
		for j < len(s) && s[j] != 'm' {
			j++
		}
		if j >= len(s) {
			break
		}
		i = j + 1
	}
	return i
}
