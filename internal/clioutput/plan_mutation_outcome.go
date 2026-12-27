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
	"bytes"
	"io"
	"strings"

	"lvx-deploy/internal/clioutput/styles"
)

// PlanMutationOutcome describes a post-plan-edit CLI block: optional success line,
// optional plan-entry diff, follow-up messages, and standard review/deploy hints.
// Each message in Messages is its own block, separated from its neighbors by one blank row.
type PlanMutationOutcome struct {
	Success     Message
	Before      any
	After       any
	DiffOptions []PlanEntryDiffOption
	Messages    []Message
	NextSteps   bool
}

// PresentPlanMutationOutcome renders the full mutation output and writes it in one flush,
// separated from prior output like any other block.
func PresentPlanMutationOutcome(p Presenter, o PlanMutationOutcome) {
	text := FormatPlanMutationOutcome(p, o)
	if text == "" {
		return
	}
	_ = PresentBlock(p, text)
}

// FormatPlanMutationOutcome renders the mutation block into a string (same spacing as
// separate PresentSuccessPlanEntryChange / Message / PresentPlanNextSteps calls).
func FormatPlanMutationOutcome(p Presenter, o PlanMutationOutcome) string {
	cap, buf := capturePresenter(p)
	if hasPlanMutationSuccess(o) {
		PresentSuccessPlanEntryChange(cap, o.Success, o.Before, o.After, o.DiffOptions...)
	}
	for _, msg := range o.Messages {
		_ = cap.Message(msg)
	}
	if o.NextSteps {
		PresentPlanNextSteps(cap)
	}
	return buf.String()
}

func hasPlanMutationSuccess(o PlanMutationOutcome) bool {
	return strings.TrimSpace(o.Success.Code) != "" || strings.TrimSpace(o.Success.Details) != ""
}

func capturePresenter(p Presenter) (*ConsolePresenter, *bytes.Buffer) {
	var buf bytes.Buffer
	cap := NewTestConsolePresenter(&buf, io.Discard)
	if cp, ok := p.(*ConsolePresenter); ok {
		cap.styles = cp.styles
	} else if sp, ok := p.(interface{ Styles() *styles.Styles }); ok {
		cap.styles = sp.Styles()
	}
	return cap, &buf
}
