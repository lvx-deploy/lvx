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
	"context"
	"strings"
	"testing"
)

type stubPresenter struct {
	Presenter
	got Message
}

func (s *stubPresenter) Message(msg Message) error {
	s.got = msg
	return nil
}

func TestFromContext_Fallback(t *testing.T) {
	p := FromContext(context.Background())
	if p == nil {
		t.Fatal("expected non-nil presenter fallback")
	}
	if _, ok := p.(*ConsolePresenter); !ok {
		t.Fatalf("expected *ConsolePresenter, got %T", p)
	}
}

func TestWithPresenter_RoundTrip(t *testing.T) {
	stub := &stubPresenter{}
	ctx := WithPresenter(context.Background(), stub)
	got := FromContext(ctx)
	if got != stub {
		t.Fatalf("expected stub presenter from context")
	}
}

func TestConsoleFromContext(t *testing.T) {
	cp := NewConsolePresenter()
	ctx := WithPresenter(context.Background(), cp)
	got := ConsoleFromContext(ctx)
	if got != cp {
		t.Fatal("expected same ConsolePresenter from context")
	}
	fallback := ConsoleFromContext(context.Background())
	if fallback == nil {
		t.Fatal("expected non-nil fallback")
	}
}

func TestFormatMessage_NoANSIWhenColorsDisabled(t *testing.T) {
	cp := NewConsolePresenter()
	cp.DisableColors()
	out := cp.formatMessage(SuccessMessage("X", "Title", "done"))
	if strings.Contains(out, "\033[") {
		t.Fatalf("formatMessage with colors disabled should not contain ANSI: %q", out)
	}
	if !strings.Contains(out, "done") || !strings.Contains(out, "[✓]") {
		t.Fatalf("unexpected formatMessage output: %q", out)
	}
}

func TestFormatMessage_ConsoleUsesDetailsNotTitle(t *testing.T) {
	cp := NewConsolePresenter()
	cp.DisableColors()
	msg := SuccessMessage("CODE", "UniqueTitleXYZ", "unique details body")
	out := cp.formatMessage(msg)
	if strings.Contains(out, "UniqueTitleXYZ") {
		t.Fatalf("console formatMessage must not include Title: %q", out)
	}
	if !strings.Contains(out, "unique details body") {
		t.Fatalf("console formatMessage must include Details: %q", out)
	}
}

func TestFormatMessage_UniformSpacing(t *testing.T) {
	cp := NewConsolePresenter()
	cp.DisableColors()

	success := cp.formatMessage(SuccessMessage("S", "T", "added"))
	if success != "[✓] added\n\n" {
		t.Fatalf("success spacing: %q", success)
	}

	info := cp.formatMessage(InfoMessage("I", "T", "hint line"))
	if info != "hint line\n\n" {
		t.Fatalf("info spacing: %q", info)
	}

	// Catalog Details with leading/trailing newlines must not stack blanks.
	trimmed := cp.formatMessage(InfoMessage("I", "T", "\nRun plan\nRun deploy\n"))
	if trimmed != "Run plan\nRun deploy\n\n" {
		t.Fatalf("trimmed info spacing: %q", trimmed)
	}

	warn := cp.formatMessage(WarningMessage("W", "T", "careful"))
	if warn != "<!> careful\n\n" {
		t.Fatalf("warn spacing: %q", warn)
	}

	fail := cp.formatMessage(ErrorMessage("E", "T", "boom"))
	if fail != "[✗] boom\n\n" {
		t.Fatalf("error spacing: %q", fail)
	}

	// Back-to-back success + info (delete → plan hint) leaves exactly one blank between.
	combined := success + trimmed
	if !strings.Contains(combined, "added\n\nRun plan") {
		t.Fatalf("expected single blank between messages, got %q", combined)
	}
	if strings.Contains(combined, "added\n\n\nRun") {
		t.Fatalf("stacked blanks between messages: %q", combined)
	}
}

func TestConsolePresenter_MessageBlock(t *testing.T) {
	var stdout, stderr strings.Builder
	cp := NewTestConsolePresenter(&stdout, &stderr)
	if err := cp.MessageBlock([]Message{
		ErrorMessage("FIRST", "", "first issue"),
		ErrorMessage("SECOND", "", "second issue"),
	}); err != nil {
		t.Fatal(err)
	}
	if stdout.String() != "" {
		t.Fatalf("stdout = %q", stdout.String())
	}
	if got, want := stderr.String(), "[✗] first issue\n\n[✗] second issue\n"; got != want {
		t.Fatalf("message block = %q, want %q", got, want)
	}
}
