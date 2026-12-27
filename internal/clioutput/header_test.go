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
)

func TestRenderPlanHeaderCompact(t *testing.T) {
	sty := styles.New(false)
	got := RenderPlanHeaderCompact(sty, "lvx-testy", "prj-edkytmtf", []HeaderEntry{
		{Key: "Provider", Value: "AWS"},
		{Key: "Account", Value: "123456789012"},
		{Key: "Region", Value: "us-west-2"},
	})
	want := "LVX Deploy Plan\nlvx-testy (prj-edkytmtf) • AWS us-west-2 (123456789012)"
	if got != want {
		t.Fatalf("RenderPlanHeaderCompact:\n got %q\nwant %q", got, want)
	}

	got = RenderPlanHeaderCompact(sty, "demo", "prj-test", nil)
	want = "LVX Deploy Plan\ndemo (prj-test)"
	if got != want {
		t.Fatalf("project only:\n got %q\nwant %q", got, want)
	}

	got = RenderPlanHeaderCompact(sty, "", "", []HeaderEntry{{Key: "Provider", Value: "AWS"}})
	want = "LVX Deploy Plan\nAWS"
	if got != want {
		t.Fatalf("provider only:\n got %q\nwant %q", got, want)
	}
}

func TestRenderPlanHeaderCompactOmitsDefaultAccount(t *testing.T) {
	sty := styles.New(false)
	got := RenderPlanHeaderCompact(sty, "demo", "prj-test", []HeaderEntry{
		{Key: "Provider", Value: "AWS"},
		{Key: "Region", Value: "us-west-2"},
		{Key: "Account", Value: "(default)"},
	})
	want := "LVX Deploy Plan\ndemo (prj-test) • AWS us-west-2"
	if got != want {
		t.Fatalf("RenderPlanHeaderCompact:\n got %q\nwant %q", got, want)
	}
}

func TestRenderPlanHeaderCompactNormalizesProvider(t *testing.T) {
	sty := styles.New(false)
	got := RenderPlanHeaderCompact(sty, "demo", "prj-test", []HeaderEntry{
		{Key: "Provider", Value: "aws"},
		{Key: "Region", Value: "us-west-2"},
		{Key: "Account", Value: "123"},
	})
	want := "LVX Deploy Plan\ndemo (prj-test) • AWS us-west-2 (123)"
	if got != want {
		t.Fatalf("RenderPlanHeaderCompact:\n got %q\nwant %q", got, want)
	}
}

func TestRenderCommandHeaderCompactProductOnly(t *testing.T) {
	t.Parallel()
	sty := styles.New(false)
	got := RenderCommandHeaderCompact(sty, "", "demo", "prj-test", []HeaderEntry{
		{Key: "Provider", Value: "AWS"},
		{Key: "Region", Value: "us-west-2"},
	})
	want := "LVX Deploy\ndemo (prj-test) • AWS us-west-2"
	if got != want {
		t.Fatalf("RenderCommandHeaderCompact product-only:\n got %q\nwant %q", got, want)
	}
}

func TestRenderCommandHeaderCompactUsesDefaultContextColor(t *testing.T) {
	header := RenderCommandHeaderCompact(styles.New(true), "Plan", "demo", "prj-test", []HeaderEntry{
		{Key: "Provider", Value: "AWS"},
		{Key: "Region", Value: "us-west-2"},
	})
	_, context, _ := strings.Cut(header, "\n")
	if want := "demo (prj-test) • AWS us-west-2"; context != want {
		t.Fatalf("context line: got %q, want %q", context, want)
	}
}

func TestRenderCommandHeaderCompactExtras(t *testing.T) {
	sty := styles.New(false)
	got := RenderCommandHeaderCompact(sty, "Example", "demo", "prj-test", []HeaderEntry{
		{Key: "Provider", Value: "AWS"},
		{Key: "Region", Value: "us-west-2"},
		{Key: "Account", Value: "111"},
		{Key: "Mode", Value: "dry-run"},
	})
	want := "LVX Deploy Example\ndemo (prj-test) • AWS us-west-2 (111) • Mode: dry-run"
	if got != want {
		t.Fatalf("RenderCommandHeaderCompact:\n got %q\nwant %q", got, want)
	}
}

func TestAppendSection(t *testing.T) {
	sty := styles.New(false)
	lines := AppendSection([]string{"header"}, sty, "Order of Operations", "  1/1 Create Service")
	joined := strings.Join(lines, "\n")
	if !strings.Contains(joined, "Order of Operations") || !strings.Contains(joined, "Create Service") {
		t.Fatalf("unexpected: %q", joined)
	}
	if strings.Contains(joined, strings.Repeat("─", 80)) {
		t.Fatal("AppendSection must not add full-width section rules")
	}
}

func TestAppendSectionEmptyBody(t *testing.T) {
	sty := styles.New(false)
	lines := AppendSection(nil, sty, "Notes", "body line")
	joined := strings.Join(lines, "\n")
	if !strings.Contains(joined, "Notes") {
		t.Fatalf("missing title: %q", joined)
	}
	if !strings.Contains(joined, "body line") {
		t.Fatalf("missing body: %q", joined)
	}
	if lines[len(lines)-1] == "" {
		t.Fatalf("expected no trailing blank line on section block, got %q", lines[len(lines)-1])
	}
}

func TestBracketCheckbox(t *testing.T) {
	sty := styles.New(false)
	if got := BracketCheckbox(sty, CheckboxSuccess); got != "[✓]" {
		t.Fatalf("success: %q", got)
	}
	if got := BracketCheckbox(sty, CheckboxFail); got != "[✗]" {
		t.Fatalf("fail: %q", got)
	}
	if got := BracketCheckbox(sty, CheckboxWarn); got != "<!>" {
		t.Fatalf("warn: %q", got)
	}
	if got := BracketCheckbox(sty, CheckboxInfo); got != "(ℹ)" {
		t.Fatalf("info: %q", got)
	}
	if got := BracketCheckbox(sty, CheckboxSkip); got != "[-]" {
		t.Fatalf("skip: %q", got)
	}
	if got := BracketCheckbox(sty, CheckboxPending); got != "[ ]" {
		t.Fatalf("pending: %q", got)
	}
}

func TestStatusLine(t *testing.T) {
	sty := styles.New(false)
	if got := StatusLine(sty, CheckboxSuccess, "done"); got != "[✓] done" {
		t.Fatalf("success: %q", got)
	}
	if got := StatusLine(sty, CheckboxWarn, "careful"); got != "<!> careful" {
		t.Fatalf("warn: %q", got)
	}
	if got := StatusLine(sty, CheckboxFail, "boom"); got != "[✗] boom" {
		t.Fatalf("fail: %q", got)
	}
	if got := StatusLine(sty, CheckboxInfo, "note"); got != "(ℹ) note" {
		t.Fatalf("info: %q", got)
	}
}

func TestBullet(t *testing.T) {
	if got := Bullet(nil); got != "•" {
		t.Fatalf("nil styles: %q", got)
	}
	sty := styles.New(false)
	if got := Bullet(sty); got != "•" {
		t.Fatalf("plain: %q", got)
	}
}

func TestPlanStepMark(t *testing.T) {
	sty := styles.New(false)
	if got := PlanStepMark(sty, CheckboxPending); got != "•" {
		t.Fatalf("pending: %q", got)
	}
	if got := PlanStepMark(sty, CheckboxSuccess); got != "[✓]" {
		t.Fatalf("success: %q", got)
	}
	if got := PlanStepMark(sty, CheckboxFail); got != "[✗]" {
		t.Fatalf("fail: %q", got)
	}
}

func TestStatusBadge(t *testing.T) {
	sty := styles.New(false)
	cases := map[string]string{
		"OK":   "[✓] OK  ",
		"WARN": "<!> WARN",
		"FAIL": "[✗] FAIL",
		"SKIP": "[-] SKIP",
	}
	for status, want := range cases {
		if got := StatusBadge(sty, status); got != want {
			t.Fatalf("%s: got %q want %q", status, got, want)
		}
	}
	// All badges share the same visible width so checklist columns align.
	okW := len([]rune(StatusBadge(sty, "OK")))
	for _, status := range []string{"WARN", "FAIL", "SKIP"} {
		if w := len([]rune(StatusBadge(sty, status))); w != okW {
			t.Fatalf("%s width %d != OK width %d", status, w, okW)
		}
	}
}
