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

func TestFormatFixesBody_PreservesBlankLinesInFix(t *testing.T) {
	sty := styles.New(false)
	got := FormatFixesBody(sty, []FixEntry{{
		Name: "Credential Resolution",
		Fix:  "Set profile: x\n\nOr run edit",
		Kind: CheckboxFail,
	}})
	want := "1. Credential Resolution\n\n    Set profile: x\n\n    Or run edit"
	if got != want {
		t.Fatalf("got %q want %q", got, want)
	}
}

func TestFormatFixesBody_SingleFail(t *testing.T) {
	sty := styles.New(false)
	got := FormatFixesBody(sty, []FixEntry{{
		Name: "Credential Resolution",
		Fix:  "configure a profile",
		Kind: CheckboxFail,
	}})
	want := "1. Credential Resolution\n\n    configure a profile"
	if got != want {
		t.Fatalf("got %q want %q", got, want)
	}
}

func TestFormatFixesBody_MultiWarnAndFail(t *testing.T) {
	sty := styles.New(false)
	got := FormatFixesBody(sty, []FixEntry{
		{Name: "Operator Role Config", Fix: "Run bootstrap.", Kind: CheckboxWarn},
		{Name: "Deploy Permissions", Fix: "Attach policy.", Kind: CheckboxWarn},
	})
	if !strings.Contains(got, "1. Operator Role Config") || !strings.Contains(got, "2. Deploy Permissions") {
		t.Fatalf("missing numbered entries: %q", got)
	}
	if strings.Count(got, "\n\n\n") > 0 {
		t.Fatalf("stacked blanks in fixes body: %q", got)
	}
}

func TestDocument_FixesSectionMatchesManualSection(t *testing.T) {
	sty := styles.New(false)
	entries := []FixEntry{{Name: "Identity", Fix: "aws sso login", Kind: CheckboxFail}}

	var manual []string
	manual = AppendSection(manual, sty, "Fixes", FormatFixesBody(sty, entries))
	want := strings.Join(manual, "\n") + "\n"

	doc := NewDocument(sty)
	doc.FixesSection(entries)
	got := doc.String()
	if got != want {
		t.Fatalf("document FixesSection mismatch\n--- got ---\n%s--- want ---\n%s", got, want)
	}
}
