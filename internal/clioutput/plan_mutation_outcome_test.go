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
	"testing"

	"lvx-deploy/internal/clioutput/styles"
	"lvx-deploy/internal/types/common"
	plantypes "lvx-deploy/internal/types/plan"
)

func TestPlanMutationWarningUsesWarningColorAndPrecedesHints(t *testing.T) {
	var stdout, stderr strings.Builder
	cp := NewTestConsolePresenter(&stdout, &stderr)
	cp.styles = styles.New(true)
	msg := DefaultMessageRegistry.Get(WarnModelPipelineOutsideScope)
	_ = cp.Message(msg)
	PresentPlanNextSteps(cp)
	got := stdout.String()
	if !strings.Contains(got, cp.styles.Warning("<!>")) || !strings.Contains(got, cp.styles.Warning(msg.Details)) {
		t.Fatalf("warning glyph and text must use warning color: %q", got)
	}
	warningAt := strings.Index(got, "This model uses a non-text-generation pipeline")
	if warningAt < 0 || warningAt >= strings.Index(got, "Run `lvx plan`") {
		t.Fatalf("warning must precede command hints: %q", got)
	}
	if stderr.Len() != 0 {
		t.Fatalf("post-mutation warning should share the result stream: %q", stderr.String())
	}
}

func TestPresentPlanMutationOutcome_SingleWrite(t *testing.T) {
	mp := NewMockPresenter()
	entry := plantypes.Model{Component: plantypes.Component{Name: "m", ID: "mdl-test0001", OnDeploy: common.ActionCreate}}
	msg := SuccessMessage("OK", "Title", "Model m added to lvx-plan.yaml")

	PresentPlanMutationOutcome(mp, PlanMutationOutcome{
		Success:   msg,
		Before:    nil,
		After:     entry,
		NextSteps: true,
	})

	if len(mp.Writes) != 1 {
		t.Fatalf("expected 1 Write, got %d writes and %d messages", len(mp.Writes), len(mp.Messages))
	}
	if len(mp.Messages) != 0 {
		t.Fatalf("expected buffered output only, got %d Message calls", len(mp.Messages))
	}
	combined := mp.Writes[0]
	if !strings.Contains(combined, "[✓] Model m added") {
		t.Fatalf("missing success line: %q", combined)
	}
	if !strings.Contains(combined, "lvx plan") {
		t.Fatalf("missing plan review hint: %q", combined)
	}
}

func TestFormatPlanMutationOutcome_MatchesSeparateCalls(t *testing.T) {
	msg := SuccessMessage("OK", "Title", "Service api updated in lvx-plan.yaml")
	before := plantypes.Service{Component: plantypes.Component{Name: "api", ID: "srv-test0001"}}
	after := before
	after.Scaling.MinInstances = 0

	var separate strings.Builder
	cpSep := NewConsolePresenter()
	cpSep.stdout = &separate
	cpSep.DisableColors()
	PresentSuccessPlanEntryChange(cpSep, msg, before, after)
	PresentPlanNextSteps(cpSep)

	var buf strings.Builder
	cpBuf := NewConsolePresenter()
	cpBuf.stdout = &buf
	cpBuf.DisableColors()
	got := FormatPlanMutationOutcome(cpBuf, PlanMutationOutcome{
		Success:   msg,
		Before:    before,
		After:     after,
		NextSteps: true,
	})

	if got != separate.String() {
		t.Fatalf("buffered outcome mismatch\nseparate:\n%q\ngot:\n%q", separate.String(), got)
	}
}
