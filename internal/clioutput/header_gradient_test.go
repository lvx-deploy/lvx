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
	"lvx-deploy/internal/defaults"
	"lvx-deploy/internal/version"
)

func TestBrandHeaderGradientRGB_Stops(t *testing.T) {
	t.Parallel()
	cases := []struct {
		t     float64
		wantR uint8
		wantG uint8
		wantB uint8
	}{
		{t: 0.00, wantR: 255, wantG: 17, wantB: 255},
		{t: 0.33, wantR: 255, wantG: 136, wantB: 0},
		{t: 0.80, wantR: 255, wantG: 255, wantB: 0},
		{t: 1.00, wantR: 255, wantG: 255, wantB: 0},
	}
	for _, tc := range cases {
		r, g, b := brandHeaderGradientRGB(tc.t)
		if r != tc.wantR || g != tc.wantG || b != tc.wantB {
			t.Fatalf("t=%v: got rgb(%d,%d,%d) want rgb(%d,%d,%d)", tc.t, r, g, b, tc.wantR, tc.wantG, tc.wantB)
		}
	}
}

func TestBrandHeaderGradientRGB_LVXDeployLetters(t *testing.T) {
	t.Parallel()
	// Positions along the title use index / (n-1) for n runes (see formatBrandHeaderTitleGradient).
	text := defaults.ProductDisplayName
	runes := []rune(text)
	wantHex := []string{
		"FF11FF", // L @ 0%
		"FF39A9", // V @ 11.1%
		"FF6153", // X @ 22.2%
		"FF8900", // space @ 33.3%
		"FFA500", // D @ 44.4%
		"FFC100", // e @ 55.6%
		"FFDD00", // p @ 66.7%
		"FFF900", // l @ 77.8%
		"FFFF00", // o @ 88.9% (past 80% stop → yellow)
		"FFFF00", // y @ 100%
	}
	if len(wantHex) != len(runes) {
		t.Fatalf("wantHex length %d != runes %d", len(wantHex), len(runes))
	}
	for i, ch := range runes {
		tVal := float64(i) / float64(len(runes)-1)
		r, g, b := brandHeaderGradientRGB(tVal)
		got := rgbHex(r, g, b)
		if got != wantHex[i] {
			t.Fatalf("rune %q index %d t=%.4f: got #%s want #%s", ch, i, tVal, got, wantHex[i])
		}
	}
}

func TestBrandHeaderTitleLine_PlainWhenColorsDisabled(t *testing.T) {
	t.Parallel()
	plain := styles.New(false)
	brand := defaults.ProductDisplayName
	if got := BrandHeaderTitleLine(plain, brand); got != brand {
		t.Fatalf("plain: got %q want %q", got, brand)
	}
	if got := BrandHeaderTitleLine(nil, brand); got != brand {
		t.Fatalf("nil sty: got %q want %q", got, brand)
	}
}

func TestBrandHeaderTitleLine_StyledDiffersFromPlain(t *testing.T) {
	colored := styles.New(true)
	brand := defaults.ProductDisplayName
	plain := BrandHeaderTitleLine(styles.New(false), brand)
	styled := BrandHeaderTitleLine(colored, brand)
	if styled == plain {
		t.Fatalf("expected styled brand to differ from plain: %q", styled)
	}
	if strings.Contains(styled, brand) {
		t.Fatalf("styled output should be ANSI-wrapped, not contain raw brand: %q", styled)
	}
}

func TestRenderCompactCommandHeaderTitle_ComposesBrandAndDescriptor(t *testing.T) {
	t.Parallel()
	plain := styles.New(false)
	got := renderCompactCommandHeaderTitle(plain, "Plan")
	want := "LVX Deploy Plan"
	if got != want {
		t.Fatalf("plain: got %q want %q", got, want)
	}
	got = renderCompactCommandHeaderTitle(plain, "")
	if got != defaults.ProductDisplayName {
		t.Fatalf("brand only: got %q", got)
	}

	colored := styles.New(true)
	styled := renderCompactCommandHeaderTitle(colored, "Plan")
	if styled == want {
		t.Fatalf("expected styled title to differ from plain: %q", styled)
	}
	brandStyled := BrandHeaderTitleLine(colored, defaults.ProductDisplayName)
	if !strings.HasPrefix(styled, brandStyled) {
		t.Fatalf("styled title should start with gradient brand; got %q", styled)
	}
	suffix := strings.TrimPrefix(styled, brandStyled)
	if suffix != " Plan" {
		t.Fatalf("descriptor suffix should be plain text, got %q", suffix)
	}
}

func TestFormatBrandASCIIArt_PlainWhenColorsDisabled(t *testing.T) {
	t.Parallel()
	plain := styles.New(false)
	art := version.Banner()
	if got := FormatBrandASCIIArt(plain, art); got != art {
		t.Fatalf("plain banner should be unchanged")
	}
}

func TestFormatBrandASCIIArt_StyledDiffersFromPlain(t *testing.T) {
	t.Parallel()
	colored := styles.New(true)
	art := version.Banner()
	plain := FormatBrandASCIIArt(styles.New(false), art)
	styled := FormatBrandASCIIArt(colored, art)
	if styled == plain {
		t.Fatalf("expected styled banner to differ from plain")
	}
	if strings.Contains(styled, art) {
		t.Fatalf("styled banner should not contain raw unstyled art")
	}
}

func TestFormatBrandASCIIArt_ColumnGradient(t *testing.T) {
	t.Parallel()
	// Left column uses the gradient start; right column uses the end stop.
	if r, _, _ := brandHeaderGradientRGB(0); r != 255 {
		t.Fatalf("sanity")
	}
	left := renderBrandGradientRune('L', 0, false)
	right := renderBrandGradientRune('R', 1, false)
	if left == right {
		t.Fatalf("expected different styling for t=0 vs t=1")
	}
}

func rgbHex(r, g, b uint8) string {
	const hexdigits = "0123456789ABCDEF"
	return string([]byte{
		hexdigits[r>>4], hexdigits[r&0xf],
		hexdigits[g>>4], hexdigits[g&0xf],
		hexdigits[b>>4], hexdigits[b&0xf],
	})
}
