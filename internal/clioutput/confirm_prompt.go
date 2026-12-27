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

const confirmWarnContinuationIndent = "    "

// ConfirmDialog separates warning notice copy from the yes/no question line.
// Use WarningSections for multiple topics (each rendered with its own leading <!>).
type ConfirmDialog struct {
	WarningSections []string
	Question        string
	// DefaultYes allows an explicit Enter to accept a non-destructive choice. EOF always declines.
	DefaultYes bool
	// Strict refuses to skip the dialog when the caller passes --yes.
	Strict bool
	// StrictSkip is appended to the error returned when Strict is skipped.
	StrictSkip string
}

// NewConfirmDialog builds a dialog with one or more plain-text warning sections.
func NewConfirmDialog(question string, sections ...string) ConfirmDialog {
	return ConfirmDialog{
		WarningSections: sections,
		Question:        question,
	}
}

// MergeConfirmDialogs combines handler-supplied dialogs into one user-facing prompt.
// Warning sections are appended in order; the first non-empty Question wins, else defaultQuestion.
// The second return value is false when there is no warning copy to show.
func MergeConfirmDialogs(dialogs []ConfirmDialog, defaultQuestion string) (ConfirmDialog, bool) {
	var sections []string
	var skips []string
	question := strings.TrimSpace(defaultQuestion)
	strict := false
	for _, d := range dialogs {
		sections = append(sections, d.warningSections()...)
		if question == "" {
			question = strings.TrimSpace(d.Question)
		}
		if d.Strict {
			strict = true
			if skip := strings.TrimSpace(d.StrictSkip); skip != "" {
				skips = append(skips, skip)
			}
		}
	}
	if len(sections) == 0 {
		return ConfirmDialog{}, false
	}
	return ConfirmDialog{
		WarningSections: sections,
		Question:        question,
		Strict:          strict,
		StrictSkip:      strings.Join(skips, "\n"),
	}, true
}

// HasWarning reports whether the dialog includes notice text to print before the question.
func (d ConfirmDialog) HasWarning() bool {
	return len(d.warningSections()) > 0
}

func (d ConfirmDialog) warningSections() []string {
	if len(d.WarningSections) > 0 {
		out := make([]string, 0, len(d.WarningSections))
		for _, section := range d.WarningSections {
			section = strings.TrimSpace(section)
			if section != "" {
				out = append(out, section)
			}
		}
		return out
	}
	return nil
}

func (d ConfirmDialog) formattedWarning(sty *styles.Styles) string {
	return FormatConfirmWarningSections(sty, d.warningSections())
}

// FormatConfirmWarningSections styles each section with FormatConfirmWarningPrompt and
// joins them with a blank line. Empty sections are skipped.
func FormatConfirmWarningSections(sty *styles.Styles, sections []string) string {
	var blocks []string
	for _, section := range sections {
		section = strings.TrimSpace(section)
		if section == "" {
			continue
		}
		if block := FormatConfirmWarningPrompt(sty, section); block != "" {
			blocks = append(blocks, block)
		}
	}
	return strings.Join(blocks, "\n\n")
}

// FormatConfirmWarningPrompt styles a multi-line warning block with a leading <!> on the
// first non-empty line and warning-colored continuation lines.
func FormatConfirmWarningPrompt(sty *styles.Styles, body string) string {
	body = strings.TrimRight(body, "\n")
	if body == "" {
		return ""
	}

	lines := strings.Split(body, "\n")
	var b strings.Builder
	wroteFirst := false
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if !wroteFirst {
			if line == "" {
				continue
			}
			b.WriteString(StatusLine(sty, CheckboxWarn, line))
			wroteFirst = true
			continue
		}
		b.WriteString("\n")
		if line == "" {
			continue
		}
		b.WriteString(WarnLine(sty, confirmWarnContinuationIndent+line))
	}
	return b.String()
}
