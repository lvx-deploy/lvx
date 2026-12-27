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
	"lvx-deploy/internal/types/plan"
)

func TestDocument_MatchesAppendSectionLayout(t *testing.T) {
	sty := styles.New(false)
	header := RenderPlanHeaderCompact(sty, "demo", "prj-test", nil)

	var lines []string
	for _, line := range strings.Split(strings.TrimSpace(header), "\n") {
		lines = append(lines, line)
	}
	lines = AppendSection(lines, sty, "Order of Operations", "  1/1 Create Service")
	lines = AppendResultFooter(lines, sty, WarnLine(sty, "PENDING"), "1 operation")
	lines = AppendPlanInfoNotes(lines, sty, []string{"Add an endpoint."})
	lines = AppendDocumentActionHint(lines, sty, "Run `lvx deploy`")
	want := strings.Join(lines, "\n") + "\n"

	doc := NewDocument(sty)
	doc.CommandHeader(header)
	doc.Section("Order of Operations", "  1/1 Create Service")
	doc.Result(WarnLine(sty, "PENDING"), "1 operation")
	doc.PlanInfoNotes([]string{"Add an endpoint."})
	doc.ActionHint("Run `lvx deploy`")

	got := doc.String()
	if got != want {
		t.Fatalf("document layout mismatch\n--- got ---\n%s--- want ---\n%s", got, want)
	}
	AssertDocumentInvariants(t, "document_plan_layout", got)
}

func TestDocument_EnsureGapAndAppendLine(t *testing.T) {
	sty := styles.New(false)
	doc := NewDocument(sty)
	doc.CommandHeader(RenderPlanHeaderCompact(sty, "demo", "prj-test", nil))
	doc.AppendLine("line one")
	doc.EnsureGap()
	doc.AppendLine("line two")

	got := doc.String()
	if !strings.Contains(got, "line one\n\nline two") {
		t.Fatalf("EnsureGap should separate blocks:\n%s", got)
	}
	AssertDocumentInvariants(t, "document_ensure_gap", got)
}

func TestDocument_AppendPlanEntryChange_Spacing(t *testing.T) {
	sty := styles.New(false)
	doc := NewDocument(sty)
	doc.AppendLine("[✓] lvx-state.yaml created")
	entry := plan.Model{Component: plan.Component{Name: "demo", ID: "mdl-test0001", OnDeploy: common.ActionCreate}}
	doc.AppendPlanEntryChange(nil, entry)

	got := strings.Join(doc.Lines(), "\n")
	if !strings.Contains(got, "[✓] lvx-state.yaml created\n\n+ name:") {
		t.Fatalf("AppendPlanEntryChange should gap before diff:\n%s", got)
	}
}

func TestDocument_LeadStatusContinuedStream(t *testing.T) {
	sty := styles.New(false)
	doc := NewDocument(sty)
	doc.AppendLine("prior stream line")
	doc.LeadStatus(CheckboxFail, "Cannot delete project")
	doc.Section("Remaining components", "  service: api (srv-1)")

	got := doc.String()
	if !strings.Contains(got, "prior stream line\n\n[✗] Cannot delete project") {
		t.Fatalf("LeadStatus should gap after prior content:\n%s", got)
	}
	AssertDocumentInvariants(t, "document_lead_status", got)
}
