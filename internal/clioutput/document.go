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

// Document accumulates line-oriented CLI output (plan, preflight, audit) using the
// CLI output layer spacing contract in layout.go. Prefer Document over manual []string assembly.
type Document struct {
	sty   *styles.Styles
	lines []string
}

// NewDocument returns an empty document using sty for section titles and hints.
func NewDocument(sty *styles.Styles) *Document {
	return &Document{sty: sty}
}

// CommandHeader appends the lines from RenderCommandHeaderCompact (no trailing blank row).
// The next Section or PlanInfoNotes call supplies separation via AppendSection / AppendPlanInfoNotes.
func (d *Document) CommandHeader(compact string) {
	compact = strings.TrimSpace(compact)
	if compact == "" {
		return
	}
	for _, line := range strings.Split(compact, "\n") {
		d.lines = append(d.lines, line)
	}
}

// Section appends a titled section with optional body text.
func (d *Document) Section(title, body string) {
	d.lines = AppendSection(d.lines, d.sty, title, body)
}

// EnsureGap inserts one blank row when the document has content and the last line is not blank.
// Use before appending to a continued stream document (e.g. bootstrap Result after Progress).
func (d *Document) EnsureGap() {
	if len(d.lines) == 0 {
		return
	}
	if d.lines[len(d.lines)-1] != "" {
		d.lines = append(d.lines, "")
	}
}

// AppendLine appends a single line with no extra spacing (use EnsureGap or AppendBlock between blocks).
func (d *Document) AppendLine(line string) {
	d.lines = append(d.lines, line)
}

// AppendLines appends multiple lines contiguously (no blank rows between them).
func (d *Document) AppendLines(lines ...string) {
	d.lines = append(d.lines, lines...)
}

// AppendLinesWithGap appends lines separated by one blank row (peer command/hint blocks).
func (d *Document) AppendLinesWithGap(lines ...string) {
	for i, line := range lines {
		d.AppendLine(line)
		if i < len(lines)-1 {
			d.EnsureGap()
		}
	}
}

// LeadStatus appends a StatusLine as the first line or after EnsureGap when continuing a stream.
func (d *Document) LeadStatus(kind CheckboxKind, body string) {
	if len(d.lines) > 0 {
		d.EnsureGap()
	}
	d.AppendLine(StatusLine(d.sty, kind, body))
}

// FixesSection appends a Fixes section when entries is non-empty.
func (d *Document) FixesSection(entries []FixEntry) {
	body := FormatFixesBody(d.sty, entries)
	if body == "" {
		return
	}
	d.Section("Fixes", body)
}

// AppendBlock appends a multiline text block. When the document already has lines, one blank
// row is inserted before the block (same gap as after FormatCommandDocumentHeader).
func (d *Document) AppendBlock(text string) {
	d.lines = appendMultilineFollowUp(d.lines, text)
}

// AppendPlanEntryChange appends a styled plan-entry diff after prior document lines,
// using AppendBlock so spacing matches PresentSuccessPlanEntryChange.
func (d *Document) AppendPlanEntryChange(before, after any, opts ...PlanEntryDiffOption) {
	diff, err := FormatPlanEntryChange(d.sty, before, after, opts...)
	if err != nil || strings.TrimSpace(diff) == "" {
		return
	}
	d.AppendBlock(strings.TrimSuffix(diff, "\n"))
}

func appendMultilineFollowUp(lines []string, text string) []string {
	text = strings.TrimRight(text, "\n")
	if text == "" {
		return lines
	}
	if len(lines) > 0 && lines[len(lines)-1] != "" {
		lines = append(lines, "")
	}
	return append(lines, strings.Split(text, "\n")...)
}

// PlanInfoNotes appends (ℹ) guidance lines after Result (no section title).
// On a plan document these come before <!> warnings. The command hint is last.
func (d *Document) PlanInfoNotes(notes []string) {
	d.lines = AppendPlanInfoNotes(d.lines, d.sty, notes)
}

// Result appends the standard Result footer and a trailing section gap for a following ActionHint or block.
func (d *Document) Result(label, detail string) {
	d.lines = AppendResultFooter(d.lines, d.sty, label, detail)
}

// ResultTerminal appends Result as the document's last line (no trailing section gap).
func (d *Document) ResultTerminal(label, detail string) {
	d.lines = AppendResultFooterTerminal(d.lines, d.sty, label, detail)
}

// ActionHint appends cyan guidance after Result (one blank line before the hint).
func (d *Document) ActionHint(hint string) {
	d.lines = AppendDocumentActionHint(d.lines, d.sty, hint)
}

// Lines returns the accumulated document lines (without a final document-level newline).
func (d *Document) Lines() []string {
	return d.lines
}

// String renders the document with a trailing newline.
func (d *Document) String() string {
	return renderDocumentLines(d.lines)
}

// renderDocumentLines joins document lines. A final blank row (section gap after Result) already
// ends the string with "\n\n"; otherwise exactly one trailing "\n" is added.
func renderDocumentLines(lines []string) string {
	if len(lines) == 0 {
		return ""
	}
	s := strings.Join(lines, "\n")
	// A final "" line is a blank row in the document; Join only adds one "\n" after it.
	if lines[len(lines)-1] == "" {
		if !strings.HasSuffix(s, "\n\n") {
			s += "\n"
		}
		return s
	}
	if !strings.HasSuffix(s, "\n") {
		s += "\n"
	}
	return s
}
