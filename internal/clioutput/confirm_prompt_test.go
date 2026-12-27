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
	"os"
	"strings"
	"testing"

	"lvx-deploy/internal/clioutput/styles"
)

func TestFormatConfirmWarningPrompt_CatalogDetailLinesNoDoubleIndent(t *testing.T) {
	sty := styles.New(false)
	section := PlainMultilineDetails(DetailLines(
		"Estimated model weight size is 51.7 GiB, which exceeds the ~22 GiB of GPU memory available on g5.xlarge.",
		"",
		"Consider an instance type with greater GPU capacity, such as g5.12xlarge.",
		"Estimated weight size does not include runtime memory overhead.",
	))
	got := FormatConfirmWarningPrompt(sty, section)
	if strings.Contains(got, "        Consider") {
		t.Fatalf("double indent: %q", got)
	}
	if !strings.Contains(got, "\n    Consider an instance type with greater GPU capacity") {
		t.Fatalf("expected single continuation indent: %q", got)
	}
}

func TestFormatConfirmWarningPrompt_FirstLineGlyph(t *testing.T) {
	sty := styles.New(false)
	got := FormatConfirmWarningPrompt(sty, "Model foo is 50 GB.\n\nPre-stage with lvx model add foo.")
	if !strings.HasPrefix(got, "<!> Model foo is 50 GB.") {
		t.Fatalf("first line: %q", got)
	}
	if !strings.Contains(got, "\n    Pre-stage with lvx model add foo.") {
		t.Fatalf("continuation: %q", got)
	}
}

func TestFormatConfirmWarningSections_MultipleGlyphs(t *testing.T) {
	sty := styles.New(false)
	got := FormatConfirmWarningSections(sty, []string{
		"Model foo is 50 GB.",
		"Estimated weight exceeds GPU memory on g5.xlarge.",
	})
	if strings.Count(got, "<!>") != 2 {
		t.Fatalf("expected two warning glyphs: %q", got)
	}
	if !strings.Contains(got, "<!> Model foo is 50 GB.") {
		t.Fatalf("first section: %q", got)
	}
	if !strings.Contains(got, "<!> Estimated weight exceeds GPU memory on g5.xlarge.") {
		t.Fatalf("second section: %q", got)
	}
	if !strings.Contains(got, "\n\n") {
		t.Fatalf("expected blank line between sections: %q", got)
	}
}

func TestFormatConfirmWarningSections_SkipsEmpty(t *testing.T) {
	sty := styles.New(false)
	got := FormatConfirmWarningSections(sty, []string{"", "  ", "Only section"})
	if strings.Count(got, "<!>") != 1 {
		t.Fatalf("got %q", got)
	}
}

func TestConfirmDialog_WarningSectionsPreferred(t *testing.T) {
	d := ConfirmDialog{
		WarningSections: []string{"section A"},
	}
	if !d.HasWarning() {
		t.Fatal("expected warning")
	}
	sections := d.warningSections()
	if len(sections) != 1 || sections[0] != "section A" {
		t.Fatalf("sections = %v", sections)
	}
}

func TestNewConfirmDialog(t *testing.T) {
	d := NewConfirmDialog("Continue?", "warn one", "warn two")
	if d.Question != "Continue?" {
		t.Fatalf("question = %q", d.Question)
	}
	if len(d.warningSections()) != 2 {
		t.Fatalf("sections = %v", d.warningSections())
	}
}

func TestMergeConfirmDialogs_CombinesSectionsAndQuestion(t *testing.T) {
	merged, ok := MergeConfirmDialogs([]ConfirmDialog{
		{WarningSections: []string{"download warning"}, Question: "First question?"},
		{WarningSections: []string{"gpu warning"}, Question: "Second question?"},
	}, "")
	if !ok {
		t.Fatal("expected merge")
	}
	if got := merged.warningSections(); len(got) != 2 || got[0] != "download warning" || got[1] != "gpu warning" {
		t.Fatalf("sections = %v", got)
	}
	if merged.Question != "First question?" {
		t.Fatalf("question = %q", merged.Question)
	}
}

func TestMergeConfirmDialogs_DefaultQuestion(t *testing.T) {
	merged, ok := MergeConfirmDialogs([]ConfirmDialog{
		{WarningSections: []string{"only warning"}},
	}, "Default?")
	if !ok {
		t.Fatal("expected merge")
	}
	if merged.Question != "Default?" {
		t.Fatalf("question = %q", merged.Question)
	}
}

func TestMergeConfirmDialogs_Strict(t *testing.T) {
	merged, ok := MergeConfirmDialogs([]ConfirmDialog{
		{WarningSections: []string{"download"}, Question: "Continue?"},
		{WarningSections: []string{"jump"}, Strict: true, StrictSkip: "Pass --instance-type p5.48xlarge to use it."},
	}, "")
	if !ok || !merged.Strict || merged.StrictSkip != "Pass --instance-type p5.48xlarge to use it." {
		t.Fatalf("merged = %#v ok=%v", merged, ok)
	}
	if len(merged.WarningSections) != 2 {
		t.Fatalf("sections = %v", merged.WarningSections)
	}
}

func TestMergeConfirmDialogs_Empty(t *testing.T) {
	if _, ok := MergeConfirmDialogs(nil, "Default?"); ok {
		t.Fatal("expected no merge for empty input")
	}
	if _, ok := MergeConfirmDialogs([]ConfirmDialog{{Question: "Q?"}}, ""); ok {
		t.Fatal("expected no merge without warning copy")
	}
}

func TestConfirmDialogDefaultOnlyAppliesOnEnter(t *testing.T) {
	for _, tc := range []struct {
		name, input      string
		defaultYes, want bool
		suffix           string
	}{
		{"normal", "\n", false, false, "[y/N]"},
		{"prefill", "\n", true, true, "[Y/n]"},
		{"decline", "n\n", true, false, "[Y/n]"},
		{"eof", "", true, false, "[Y/n]"},
		{"invalid", "maybe\n", true, false, "[Y/n]"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			reader, writer, err := os.Pipe()
			if err != nil {
				t.Fatal(err)
			}
			defer reader.Close()
			if _, err := writer.WriteString(tc.input); err != nil {
				t.Fatal(err)
			}
			writer.Close()
			previous := os.Stdin
			os.Stdin = reader
			defer func() { os.Stdin = previous }()
			output := &bytes.Buffer{}
			cp := &ConsolePresenter{stdout: output, stderr: output, styles: styles.New(false)}
			if got := cp.ConfirmWithDialog(ConfirmDialog{Question: "Include details?", DefaultYes: tc.defaultYes}); got != tc.want || !strings.Contains(output.String(), tc.suffix) {
				t.Fatalf("answer %v, output %q", got, output)
			}
		})
	}
}
