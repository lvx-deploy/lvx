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

package styles

import (
	"regexp"
	"strings"
	"testing"
)

func TestStyles_DisabledReturnsPlainText(t *testing.T) {
	s := New(false)
	in := "hello"
	if got := s.Success(in); got != in {
		t.Fatalf("Success: got %q want %q", got, in)
	}
	if got := s.Warning(in); got != in {
		t.Fatalf("Warning: got %q want %q", got, in)
	}
	if got := s.Error(in); got != in {
		t.Fatalf("Error: got %q want %q", got, in)
	}
	if got := s.Info(in); got != in {
		t.Fatalf("Info: got %q want %q", got, in)
	}
	if got := s.Bold(in); got != in {
		t.Fatalf("Bold: got %q want %q", got, in)
	}
	if got := s.BoldUnderline(in); got != in {
		t.Fatalf("BoldUnderline: got %q want %q", got, in)
	}
	if got := s.Muted(in); got != in {
		t.Fatalf("Muted: got %q want %q", got, in)
	}
	if got := s.Activity(in); got != in {
		t.Fatalf("Activity: got %q want %q", got, in)
	}
}

func TestStyles_EnabledAppliesANSI(t *testing.T) {
	s := New(true)
	got := s.Error("fail")
	if got == "fail" {
		t.Fatal("expected ANSI styling when enabled")
	}
	if !strings.Contains(got, "fail") {
		t.Fatalf("styled output missing original text: %q", got)
	}
}

func TestStyles_MultilineHasNoTrailingPadding(t *testing.T) {
	s := New(true)
	got := s.Warning("short\n\na much longer line than the first")
	plain := regexp.MustCompile(`\x1b\[[0-9;]*m`).ReplaceAllString(got, "")
	want := "short\n\na much longer line than the first"
	if plain != want {
		t.Fatalf("multi-line styled text should keep line widths\n got %q\nwant %q", plain, want)
	}
}

func TestStyles_BoldUnderlineAppliesANSI(t *testing.T) {
	s := New(true)
	got := s.BoldUnderline("Starting Deployment")
	if got == "Starting Deployment" {
		t.Fatal("expected ANSI styling when enabled")
	}
	if !strings.Contains(got, "\x1b[4m") {
		t.Fatalf("expected underline SGR in %q", got)
	}
}

func TestStyles_Disable(t *testing.T) {
	s := New(true)
	s.Disable()
	if s.Enabled() {
		t.Fatal("expected Enabled false after Disable")
	}
	if got := s.Success("ok"); got != "ok" {
		t.Fatalf("after Disable got %q", got)
	}
}

func TestDetectEnabled_NO_COLOR(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	t.Setenv("TERM", "xterm-256color")
	if DetectEnabled() {
		t.Fatal("expected DetectEnabled false when NO_COLOR is set")
	}
}

func TestMutedStyle_BoldStyle_Disabled(t *testing.T) {
	s := New(false)
	if got := s.MutedStyle().Render("x"); got != "x" {
		t.Fatalf("MutedStyle disabled: got %q", got)
	}
	if got := s.BoldStyle().Render("x"); got != "x" {
		t.Fatalf("BoldStyle disabled: got %q", got)
	}
	var nilSty *Styles
	if got := nilSty.MutedStyle().Render("x"); got != "x" {
		t.Fatalf("nil MutedStyle: got %q", got)
	}
	if got := nilSty.BoldStyle().Render("x"); got != "x" {
		t.Fatalf("nil BoldStyle: got %q", got)
	}
}

func TestMutedStyle_BoldStyle_Enabled(t *testing.T) {
	s := New(true)
	if got := s.MutedStyle().Render("dim"); got == "dim" {
		t.Fatal("expected MutedStyle to apply ANSI when enabled")
	}
	if got := s.BoldStyle().Render("hi"); got == "hi" {
		t.Fatal("expected BoldStyle to apply ANSI when enabled")
	}
}
