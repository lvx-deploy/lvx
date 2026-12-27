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

	"charm.land/lipgloss/v2"
)

// brandHeaderGradientStop matches the brand gradient:
// linear-gradient(90deg, #FF11FF 0%, #FF8800 33%, #FFFF00 80%).
type brandHeaderGradientStop struct {
	pos     float64
	r, g, b float64
}

var brandHeaderGradientStops = []brandHeaderGradientStop{
	{pos: 0.00, r: 255, g: 17, b: 255},
	{pos: 0.33, r: 255, g: 136, b: 0},
	{pos: 0.80, r: 255, g: 255, b: 0},
}

func brandHeaderGradientRGB(t float64) (r, g, b uint8) {
	if t <= brandHeaderGradientStops[0].pos {
		return byteFromGradientChannel(brandHeaderGradientStops[0].r),
			byteFromGradientChannel(brandHeaderGradientStops[0].g),
			byteFromGradientChannel(brandHeaderGradientStops[0].b)
	}
	last := brandHeaderGradientStops[len(brandHeaderGradientStops)-1]
	if t >= last.pos {
		return byteFromGradientChannel(last.r),
			byteFromGradientChannel(last.g),
			byteFromGradientChannel(last.b)
	}
	for i := 1; i < len(brandHeaderGradientStops); i++ {
		curr := brandHeaderGradientStops[i]
		if t <= curr.pos {
			prev := brandHeaderGradientStops[i-1]
			span := curr.pos - prev.pos
			if span <= 0 {
				break
			}
			f := (t - prev.pos) / span
			return byteFromGradientChannel(lerpGradientChannel(prev.r, curr.r, f)),
				byteFromGradientChannel(lerpGradientChannel(prev.g, curr.g, f)),
				byteFromGradientChannel(lerpGradientChannel(prev.b, curr.b, f))
		}
	}
	return byteFromGradientChannel(last.r),
		byteFromGradientChannel(last.g),
		byteFromGradientChannel(last.b)
}

func lerpGradientChannel(a, b, t float64) float64 {
	return a + (b-a)*t
}

func byteFromGradientChannel(v float64) uint8 {
	if v <= 0 {
		return 0
	}
	if v >= 255 {
		return 255
	}
	return uint8(v + 0.5)
}

func formatBrandHeaderTitleGradient(text string) string {
	runes := []rune(text)
	if len(runes) == 0 {
		return ""
	}
	var b strings.Builder
	for i, ch := range runes {
		t := 0.0
		if len(runes) > 1 {
			t = float64(i) / float64(len(runes)-1)
		}
		b.WriteString(renderBrandGradientRune(ch, t, true))
	}
	return b.String()
}

// FormatBrandASCIIArt applies the brand gradient left-to-right by column across
// multiline ASCII art. Spaces are left unstyled so padding stays neutral.
func FormatBrandASCIIArt(sty *styles.Styles, art string) string {
	if sty == nil || !sty.Enabled() || art == "" {
		return art
	}
	return formatBrandGradientASCII(art)
}

func formatBrandGradientASCII(art string) string {
	lines := strings.Split(art, "\n")
	maxWidth := 0
	for _, line := range lines {
		if n := len([]rune(line)); n > maxWidth {
			maxWidth = n
		}
	}
	if maxWidth <= 0 {
		return art
	}
	span := float64(maxWidth - 1)
	if span <= 0 {
		span = 1
	}

	var b strings.Builder
	for lineIdx, line := range lines {
		fillSpaceBG := asciiLineHasArt(line)
		for col, ch := range []rune(line) {
			if ch == ' ' {
				if fillSpaceBG {
					b.WriteString(renderBrandBackgroundRune(' '))
				} else {
					b.WriteRune(ch)
				}
				continue
			}
			t := float64(col) / span
			b.WriteString(renderBrandGradientRune(ch, t, false))
		}
		if lineIdx < len(lines)-1 {
			b.WriteByte('\n')
		}
	}
	return b.String()
}

func asciiLineHasArt(line string) bool {
	for _, ch := range line {
		if ch != ' ' {
			return true
		}
	}
	return false
}

// brandGradientBackground keeps bright gradient foregrounds legible on light terminals.
const brandGradientBackground = "#000000"

func renderBrandBackgroundRune(ch rune) string {
	return lipgloss.NewStyle().
		Background(lipgloss.Color(brandGradientBackground)).
		Render(string(ch))
}

func renderBrandGradientRune(ch rune, t float64, bold bool) string {
	r, g, colB := brandHeaderGradientRGB(t)
	style := lipgloss.NewStyle().
		Foreground(lipgloss.Color(fmt.Sprintf("#%02X%02X%02X", r, g, colB))).
		Background(lipgloss.Color(brandGradientBackground))
	if bold {
		style = style.Bold(true)
	}
	return style.Render(string(ch))
}
