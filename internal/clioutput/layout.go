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

// Package clioutput formats all LVX Deploy terminal output. Changes to shared
// spacing and glyphs affect every command. Check the golden files and invariants.
//
// Cheat sheet - pick one surface per feature:
//
//	Document - NewDocument, CommandHeader, Section, Result, FixesSection: full pages (plan, preflight,
//	  audit, staging, bootstrap result, project delete, deploycommand blocked/resume headers).
//	WriteStream* / progress_stream.go - incremental lines (deploy journal, bootstrap steps, endpoint hints).
//	Session - SessionFromContext: Presenter + Styles + Stdout + Warn/Info (command façade).
//	WarnNotice/InfoNotice - ad-hoc warn/info when call sites only have context (fallback Warnf/Infof in tests).
//
// Glyphs: StatusLine / BracketCheckbox for outcomes; Bullet for inventories - not literal [✓], <!>, or •. Spacing: the
// output layer owns gaps between blocks (Block / PresentBlock / StreamWriter.Block / EndBlock; see block_writer.go).
// New static output: testdata/*.golden + document_invariants_test.go.
package clioutput

import (
	"fmt"
	"strings"

	"lvx-deploy/internal/clioutput/styles"
)

// ProgressEllipsis ends in-flight user-facing strings (resolve progress, watch headings,
// bootstrap step running lines, deploy journal progress). Truncated text uses ASCII "...".
const ProgressEllipsis = "…"

// Spacing contract for Format* helpers (plan, preflight, audit, prune, staging, bootstrap,
// deploy phase headings):
//
// Gaps between blocks belong to the writer, not the text: each block is written with one Block
// call (Session.Block, PresentBlock, StreamWriter.Block), which places exactly one blank row
// before and after it however the prior output ended. Blocks written line by line (step
// streams) finish with StreamWriter.EndBlock. Format* helpers never prefix a leading newline.
//
//   - Command header: FormatCommandDocumentHeader - header lines + trailing "\n\n".
//   - Fixes sections: FormatFixesBody / Document.FixesSection (shared preflight, bootstrap, credentials).
//   - Line-slice documents: use output.Document or AppendSection / AppendResultFooter for spacing
//     inside one block. CommandHeader lines do not include a trailing blank row; the first
//     Section supplies the gap after the header.
//   - Confirm prompts are blocks left open for the answer (BlockWriter.Prompt).
//   - Result footer: AppendResultFooter; trailing action hints: AppendDocumentActionHint.
//
// Progress step streams (bootstrap, deploy): section titles are Blocks; timestamped step lines
// stay contiguous under each section with no extra blank lines between steps.
//
// Incremental stdout streams use FormatStream* (strings) or WriteStream* (io.Writer) in
// stream_write.go. Never embed a leading "\n" inside FormatStream* strings or prefix the next
// Write with "\n".
//
// Live deploy footer spacing is a special case (printDeployFooterLocked); see
// internal/deploy/render/renderer_spacing.go.
//
// Document vs BlockWriter: line-slice documents carry gaps inside Document.lines; interactive
// stdout uses BlockWriter (Block / EndBlock). Live deploy headings use StreamWriter.Block with
// Deploy*Heading - not FormatDeployPhaseTitle (that helper is for strings embedded in documents).

// FormatCommandDocumentHeader formats the compact command header when it is the first
// output of a command: header lines and exactly one blank line after the context line.
func FormatCommandDocumentHeader(header string) string {
	header = strings.TrimSpace(header)
	if header == "" {
		return ""
	}
	return header + "\n\n"
}

// StreamSubphaseIndent is two leading spaces for nested stream details.
const StreamSubphaseIndent = "  "

// FormatStreamLine formats one stream line with a trailing newline (no leading newline).
func FormatStreamLine(line string) string {
	return line + "\n"
}

// FormatStreamStatus formats a StatusLine for incremental stdout (trailing newline only).
func FormatStreamStatus(sty *styles.Styles, kind CheckboxKind, body string) string {
	return StatusLine(sty, kind, body) + "\n"
}

// FormatGroupTitle formats a nested group label under a command header (preflight check groups).
// One newline after the title; the following check lines sit directly below.
func FormatGroupTitle(sty *styles.Styles, title string) string {
	return BoldHeading(sty, title) + "\n"
}

// FormatDeploySessionTitle formats the once-per-run deploy session heading (h1): bold underlined
// title, then one blank line before step output.
func FormatDeploySessionTitle(sty *styles.Styles, title string) string {
	title = strings.TrimSpace(title)
	if title == "" {
		return ""
	}
	return DeploySessionHeading(sty, title) + "\n\n"
}

// FormatDeployPhaseTitle embeds a deploy phase heading (h2) in a document string:
// DeployPhaseHeading + "\n\n". The live deploy journal uses StreamWriter.Block(DeployPhaseHeading)
// instead; do not use this helper for incremental deploy stream output.
func FormatDeployPhaseTitle(sty *styles.Styles, title string) string {
	title = strings.TrimSpace(title)
	if title == "" {
		return ""
	}
	return DeployPhaseHeading(sty, title) + "\n\n"
}

// AppendResultFooter appends the standard Result footer and a trailing blank row (section gap).
// Document.String renders that gap as "\n\n" after the Result line; ActionHint skips a second gap.
func AppendResultFooter(lines []string, _ *styles.Styles, label, detail string) []string {
	return appendResultFooter(lines, label, detail, false)
}

// AppendResultFooterTerminal appends Result as the document's last block (no trailing section gap).
func AppendResultFooterTerminal(lines []string, _ *styles.Styles, label, detail string) []string {
	return appendResultFooter(lines, label, detail, true)
}

func appendResultFooter(lines []string, label, detail string, terminal bool) []string {
	if len(lines) > 0 && lines[len(lines)-1] != "" {
		lines = append(lines, "")
	}
	if detail == "" {
		lines = append(lines, "Result: "+label)
	} else {
		lines = append(lines, fmt.Sprintf("Result: %s (%s)", label, detail))
	}
	if !terminal {
		lines = append(lines, "")
	}
	return lines
}

// AppendPlanInfoNotes appends plan preview notes after Result (no section title).
// Each note uses StatusLine(CheckboxInfo): (ℹ) glyph plus cyan body.
func AppendPlanInfoNotes(lines []string, sty *styles.Styles, notes []string) []string {
	for _, note := range notes {
		note = strings.TrimSpace(note)
		if note == "" {
			continue
		}
		if len(lines) > 0 && lines[len(lines)-1] != "" {
			lines = append(lines, "")
		}
		lines = append(lines, StatusLine(sty, CheckboxInfo, note))
	}
	return lines
}

// JoinPeerCommandHints joins command/action hint lines with one blank row between hints.
// Use in Document section bodies (audit/prune Next Steps, multi-command guidance blocks).
func JoinPeerCommandHints(hints []string) string {
	if len(hints) == 0 {
		return ""
	}
	return strings.Join(hints, "\n\n")
}

// AppendDocumentActionHint appends a guidance line after Result (one blank line before the hint).
// Use for deploy/prune next-step lines so Result stays before all action hints.
func AppendDocumentActionHint(lines []string, sty *styles.Styles, hint string) []string {
	hint = strings.TrimSpace(hint)
	if hint == "" {
		return lines
	}
	if len(lines) == 0 || lines[len(lines)-1] != "" {
		lines = append(lines, "")
	}
	lines = append(lines, InfoLine(sty, hint))
	return lines
}

// FormatContinuedActionHint formats a cyan hint line, for a Block of its own or after a Result
// that already ends with "\n\n".
func FormatContinuedActionHint(sty *styles.Styles, hint string) string {
	hint = strings.TrimSpace(hint)
	if hint == "" {
		return ""
	}
	return InfoLine(sty, hint) + "\n"
}

// FormatContinuedResult formats a Result footer to append after incremental stdout.
// Prior stream output must end with a newline; this helper trails with section spacing.
func FormatContinuedResult(label, detail string) string {
	return renderDocumentLines(AppendResultFooter(nil, nil, label, detail))
}
