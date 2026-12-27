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
	"os"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/mattn/go-isatty"
)

// Styles holds Lip Gloss tokens for console output.
type Styles struct {
	enabled bool

	success       lipgloss.Style
	warning       lipgloss.Style
	error         lipgloss.Style
	info          lipgloss.Style
	bold          lipgloss.Style
	boldUnderline lipgloss.Style
	boldInfo      lipgloss.Style
	muted         lipgloss.Style
	activity      lipgloss.Style
}

// DetectEnabled reports whether ANSI color should be used: false when NO_COLOR
// is set, TERM is dumb, or stdout is not a TTY.
func DetectEnabled() bool {
	if os.Getenv("NO_COLOR") != "" {
		return false
	}
	if os.Getenv("TERM") == "dumb" {
		return false
	}
	fd := os.Stdout.Fd()
	return isatty.IsTerminal(fd) || isatty.IsCygwinTerminal(fd)
}

// New returns a style kit. When enabled is false, all render helpers return
// plain text (no ANSI). When enabled is true, styles emit ANSI regardless of
// the process TTY (DetectEnabled decides whether to call New(true)).
// Color downsampling is handled by StyledWriter at the output layer.
func New(enabled bool) *Styles {
	s := &Styles{enabled: enabled}
	if !enabled {
		return s
	}
	s.success = lipgloss.NewStyle().Foreground(lipgloss.BrightGreen)
	s.warning = lipgloss.NewStyle().Foreground(lipgloss.BrightYellow)
	s.error = lipgloss.NewStyle().Foreground(lipgloss.BrightRed)
	s.info = lipgloss.NewStyle().Foreground(lipgloss.BrightCyan)
	s.bold = lipgloss.NewStyle().Bold(true)
	s.boldUnderline = lipgloss.NewStyle().Bold(true).Underline(true)
	s.boldInfo = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.BrightCyan)
	s.muted = lipgloss.NewStyle().Foreground(lipgloss.BrightBlack)
	s.activity = lipgloss.NewStyle().Foreground(lipgloss.BrightBlack)
	return s
}

// Disable turns off color and emphasis rendering.
func (s *Styles) Disable() {
	if s != nil {
		s.enabled = false
	}
}

// Enabled reports whether styles apply ANSI formatting.
func (s *Styles) Enabled() bool {
	return s != nil && s.enabled
}

// render styles each line separately: lipgloss pads every line of a multi-line block to the
// widest line, which leaks trailing whitespace into terminal output.
func (s *Styles) render(style lipgloss.Style, text string) string {
	if s == nil || !s.enabled {
		return text
	}
	if !strings.Contains(text, "\n") {
		return style.Render(text)
	}
	lines := strings.Split(text, "\n")
	for i, line := range lines {
		if line != "" {
			lines[i] = style.Render(line)
		}
	}
	return strings.Join(lines, "\n")
}

// Success styles text as success (bright green).
func (s *Styles) Success(text string) string { return s.render(s.success, text) }

// Warning styles text as warning (bright yellow).
func (s *Styles) Warning(text string) string { return s.render(s.warning, text) }

// Error styles text as error (bright red).
func (s *Styles) Error(text string) string { return s.render(s.error, text) }

// Info styles text as info (bright cyan).
func (s *Styles) Info(text string) string { return s.render(s.info, text) }

// Bold styles text as bold.
func (s *Styles) Bold(text string) string { return s.render(s.bold, text) }

// BoldUnderline styles text as bold with a terminal underline (deploy session h1).
func (s *Styles) BoldUnderline(text string) string { return s.render(s.boldUnderline, text) }

// BoldInfo styles text as bold info (bold bright cyan).
func (s *Styles) BoldInfo(text string) string { return s.render(s.boldInfo, text) }

// Muted styles text as muted/gray.
func (s *Styles) Muted(text string) string { return s.render(s.muted, text) }

// Activity styles transient inline progress (e.g. "Resolving model …").
// Bright black reads as dim gray on dark terminals and mid-gray on light ones.
func (s *Styles) Activity(text string) string { return s.render(s.activity, text) }

// MutedStyle returns the muted lipgloss.Style for layout APIs (borders, tree
// enumerators). When disabled or nil, returns an unstyled Style.
func (s *Styles) MutedStyle() lipgloss.Style {
	if s == nil || !s.enabled {
		return lipgloss.NewStyle()
	}
	return s.muted
}

// BoldStyle returns the bold lipgloss.Style for layout APIs (table headers).
// When disabled or nil, returns an unstyled Style.
func (s *Styles) BoldStyle() lipgloss.Style {
	if s == nil || !s.enabled {
		return lipgloss.NewStyle()
	}
	return s.bold
}
