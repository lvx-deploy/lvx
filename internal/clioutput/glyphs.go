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
	"fmt"
	"strings"

	"lvx-deploy/internal/clioutput/styles"
)

// CheckboxKind selects the bracket checkbox glyph for BracketCheckbox.
type CheckboxKind int

const (
	CheckboxPending CheckboxKind = iota
	CheckboxSuccess
	CheckboxFail
	CheckboxWarn
	CheckboxInfo
	CheckboxSkip
)

// CheckboxForLevel maps a catalog message level to the matching status mark.
func CheckboxForLevel(level MessageLevel) CheckboxKind {
	switch level {
	case LevelWarning:
		return CheckboxWarn
	case LevelError:
		return CheckboxFail
	case LevelSuccess:
		return CheckboxSuccess
	case LevelHint:
		return CheckboxInfo
	default:
		return CheckboxInfo
	}
}

// listBullet is the inventory and pending-plan mark. Line format adds one space before the item text.
const listBullet = "•"

// Bullet returns the muted list mark for inventories (resume resource lists) and
// pending plan substeps. Status outcomes use BracketCheckbox / StatusLine.
func Bullet(sty *styles.Styles) string {
	if sty == nil {
		return listBullet
	}
	return sty.Muted(listBullet)
}

// PlanStepMark returns the prefix for a verbose plan substep: Bullet when pending,
// BracketCheckbox for success/fail outcomes (matches deploy step glyphs).
func PlanStepMark(sty *styles.Styles, kind CheckboxKind) string {
	switch kind {
	case CheckboxSuccess, CheckboxFail:
		return BracketCheckbox(sty, kind)
	default:
		return Bullet(sty)
	}
}

// BracketCheckbox returns a styled status mark for the given kind:
// [✓] success, [✗] fail, <!> warn, (ℹ) info, [-] skip, [ ] pending.
// Verbose plan pending substeps and inventory lists use Bullet (•), not [ ].
//
// Outcome marks use square brackets; warn/info use distinct delimiters for scanability.
// Use via StatusLine or as the mark half of StatusBadge - do not embed literals in line helpers.
func BracketCheckbox(sty *styles.Styles, kind CheckboxKind) string {
	switch kind {
	case CheckboxSuccess:
		return SuccessLine(sty, "[✓]")
	case CheckboxFail:
		return ErrorLine(sty, "[✗]")
	case CheckboxWarn:
		return WarnLine(sty, "<!>")
	case CheckboxInfo:
		return InfoLine(sty, "(ℹ)")
	case CheckboxSkip:
		return "[-]"
	default:
		return "[ ]"
	}
}

// StatusLine returns a BracketCheckbox prefix plus a body styled for the same kind.
// Prefer this over embedding status marks inside SuccessLine/WarnLine/etc.
func StatusLine(sty *styles.Styles, kind CheckboxKind, body string) string {
	glyph := BracketCheckbox(sty, kind)
	switch kind {
	case CheckboxSuccess:
		return glyph + " " + SuccessLine(sty, body)
	case CheckboxFail:
		return glyph + " " + ErrorLine(sty, body)
	case CheckboxWarn:
		return glyph + " " + WarnLine(sty, body)
	case CheckboxInfo:
		return glyph + " " + InfoLine(sty, body)
	default:
		return glyph + " " + body
	}
}

// statusWarnContinuationIndent aligns wrapped warn lines under the first line's text (after "<!> ").
const statusWarnContinuationIndent = "    "

// StatusWarnBlock is a multi-line plan-style warning: one <!>, warn-colored continuation lines.
func StatusWarnBlock(sty *styles.Styles, lines ...string) string {
	var nonEmpty []string
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line != "" {
			nonEmpty = append(nonEmpty, line)
		}
	}
	if len(nonEmpty) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString(StatusLine(sty, CheckboxWarn, nonEmpty[0]))
	for _, line := range nonEmpty[1:] {
		b.WriteString("\n")
		b.WriteString(WarnLine(sty, statusWarnContinuationIndent+line))
	}
	return b.String()
}

// badgeLabelWidth is the visible width of OK/WARN/FAIL/SKIP so StatusBadge
// columns align: "[✓] OK  ", "<!> WARN", "[✗] FAIL", "[-] SKIP".
const badgeLabelWidth = 4

// StatusBadge returns a columnar check badge composed from BracketCheckbox plus
// a left-aligned status word. Prefer for preflight-style checklists; use
// StatusLine / BracketCheckbox for narrative messages and plan steps.
func StatusBadge(sty *styles.Styles, status string) string {
	var kind CheckboxKind
	var label string
	switch status {
	case "OK":
		kind, label = CheckboxSuccess, "OK"
	case "WARN":
		kind, label = CheckboxWarn, "WARN"
	case "FAIL":
		kind, label = CheckboxFail, "FAIL"
	case "SKIP":
		kind, label = CheckboxSkip, "SKIP"
	default:
		return "[" + status + "]"
	}

	padded := fmt.Sprintf("%-*s", badgeLabelWidth, label)
	glyph := BracketCheckbox(sty, kind)
	switch kind {
	case CheckboxSuccess:
		return glyph + " " + SuccessLine(sty, padded)
	case CheckboxWarn:
		return glyph + " " + WarnLine(sty, padded)
	case CheckboxFail:
		return glyph + " " + ErrorLine(sty, padded)
	default:
		return glyph + " " + padded
	}
}
