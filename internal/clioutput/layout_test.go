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
	"strings"
	"testing"

	"lvx-deploy/internal/clioutput/styles"
)

func TestFormatCommandDocumentHeaderSpacing(t *testing.T) {
	got := FormatCommandDocumentHeader("LVX Deploy Plan\ndemo (prj-test)")
	want := "LVX Deploy Plan\ndemo (prj-test)\n\n"
	if got != want {
		t.Fatalf("got %q want %q", got, want)
	}
}

func TestSectionTitleSpacingChain(t *testing.T) {
	sty := styles.New(false)
	var buf bytes.Buffer
	bw := NewBlockWriter(&buf)
	_ = bw.Block("LVX Deploy Cloud Bootstrap\nctx")
	_ = bw.Block(BoldHeading(sty, "Account access"))
	_, _ = bw.Write([]byte("step line\n"))
	_ = bw.Block(BoldHeading(sty, "Provisioning bootstrap IAM"))
	_, _ = bw.Write([]byte("step line 2\n"))
	_ = bw.Block(BoldHeading(sty, "Result"))
	_ = bw.Block("[✓] ok")
	_ = bw.Block(FormatContinuedActionHint(sty, "Run `lvx deploy` to apply these changes"))

	want := "LVX Deploy Cloud Bootstrap\nctx\n\nAccount access\n\nstep line\n\nProvisioning bootstrap IAM\n\nstep line 2\n\nResult\n\n[✓] ok\n\nRun `lvx deploy` to apply these changes\n"
	if got := buf.String(); got != want {
		t.Fatalf("got %q\nwant %q", got, want)
	}
	AssertDocumentInvariants(t, "bootstrap_section_chain", buf.String())
}

func TestFormatDeploySessionTitle(t *testing.T) {
	sty := styles.New(false)
	got := FormatDeploySessionTitle(sty, "Starting Deployment")
	want := "Starting Deployment\n\n"
	if got != want {
		t.Fatalf("got %q want %q", got, want)
	}
}

func TestAppendResultFooter_SectionGapAfterResult(t *testing.T) {
	got := renderDocumentLines(AppendResultFooter(nil, nil, "PENDING", "1 operation"))
	if got != "Result: PENDING (1 operation)\n\n" {
		t.Fatalf("got %q", got)
	}
}

func TestJoinPeerCommandHints(t *testing.T) {
	got := JoinPeerCommandHints([]string{"Run `lvx plan`", "Run `lvx deploy`"})
	want := "Run `lvx plan`\n\nRun `lvx deploy`"
	if got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestFormatContinuedResult(t *testing.T) {
	got := FormatContinuedResult("READY", "all checks passed")
	if got != "Result: READY (all checks passed)\n\n" {
		t.Fatalf("unexpected: %q", got)
	}
}

func TestAppendPlanInfoNotes(t *testing.T) {
	sty := styles.New(false)
	lines := AppendPlanInfoNotes([]string{"  1/1 Create Service"}, sty, []string{
		"Add an endpoint to expose a service URL.",
		"Rebuild images do not roll running services.",
	})
	got := strings.Join(lines, "\n") + "\n"
	if !strings.Contains(got, "  1/1 Create Service\n\n(ℹ) Add an endpoint") {
		t.Fatalf("expected blank before first note:\n%s", got)
	}
	if !strings.Contains(got, "(ℹ) Rebuild images do not roll running services.") {
		t.Fatalf("missing second note:\n%s", got)
	}
}

func TestAppendDocumentActionHintAfterResult(t *testing.T) {
	sty := styles.New(false)
	lines := AppendSection(nil, sty, "Order of Operations", "  1/1 Create Service")
	lines = AppendResultFooter(lines, sty, "PENDING", "1 operation")
	lines = AppendDocumentActionHint(lines, sty, "Run `lvx deploy` to apply these changes")
	got := strings.Join(lines, "\n") + "\n"
	if !strings.Contains(got, "Result: PENDING (1 operation)\n\nRun `lvx deploy`") {
		t.Fatalf("action hint must follow result:\n%s", got)
	}
}
