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
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// Output convention enforcement for cmd/ + internal/ (see AGENTS.md Output conventions).
// Carve-outs: internal/clioutput/*, **/testdata/**, *_userdata.go, lvx-auth binary, *_test.go.

type enforceRule struct {
	name      string
	pattern   *regexp.Regexp
	allowFile map[string]struct{} // basename allowlist when matched
	allowPath func(rel string) bool
}

func TestOutputConventions_EnforcedInProductCode(t *testing.T) {
	root := moduleRoot(t)
	files := collectProductGoFiles(t, root)

	rules := []enforceRule{
		{
			name:    "AppendDocumentActionHint only in internal/clioutput",
			pattern: regexp.MustCompile(`AppendDocumentActionHint\(`),
			allowPath: func(rel string) bool {
				return strings.HasPrefix(rel, "internal/clioutput/")
			},
		},
		{
			name:    "no fmt.F* to os.Stdout",
			pattern: regexp.MustCompile(`fmt\.F(?:print|printf|Sprint)\([^)]*os\.Stdout`),
		},
		{
			name:    "no fmt.Println/Print in handlers",
			pattern: regexp.MustCompile(`fmt\.Print(?:ln|f)?\(`),
			allowPath: func(rel string) bool {
				return strings.HasPrefix(rel, "internal/lvxauth/") || strings.HasPrefix(rel, "cmd/lvx-auth/")
			},
		},
		{
			name:    "no fmt.Fprint* to cobra OutOrStdout in cmd/",
			pattern: regexp.MustCompile(`fmt\.F(?:print|printf|Sprint)\([^)]*OutOrStdout\(\)`),
			allowPath: func(rel string) bool {
				return !strings.HasPrefix(rel, "cmd/")
			},
		},
		{
			name:    "Warnf/Infof only in internal/clioutput",
			pattern: regexp.MustCompile(`\bclioutput\.(?:Warnf|Infof)\(`),
			allowPath: func(rel string) bool {
				return strings.HasPrefix(rel, "internal/clioutput/")
			},
		},
		{
			name:    "deploy stream: no fmt.F*(*r.out) outside renderer_stream layer",
			pattern: regexp.MustCompile(`fmt\.F(?:print|printf)\([^)]*r\.out`),
			allowFile: map[string]struct{}{
				"renderer_stream.go":        {},
				"renderer_footer.go":        {},
				"endpoint_output_stream.go": {},
			},
		},
		{
			name:    "staging status: no fmt.F* to io.Writer in format.go",
			pattern: regexp.MustCompile(`fmt\.F(?:print|printf|Sprint)\(\s*w`),
			allowPath: func(rel string) bool {
				return rel != "cmd/staging/format.go"
			},
		},
		{
			name:    "AppendSection(nil only in internal/clioutput",
			pattern: regexp.MustCompile(`AppendSection\(nil`),
			allowPath: func(rel string) bool {
				return strings.HasPrefix(rel, "internal/clioutput/")
			},
		},
		{
			name:    "strings.Builder for CLI documents only in output helpers",
			pattern: regexp.MustCompile(`strings\.Builder`),
			allowPath: func(rel string) bool {
				if strings.HasPrefix(rel, "internal/clioutput/") {
					return true
				}
				return rel == "internal/deploy/render/endpoint_output.go"
			},
		},
		{
			name:    "no TrailingBlockBreak prefix glue",
			pattern: regexp.MustCompile(`TrailingBlockBreak\s*\+`),
		},
		{
			name:    "no Write with leading newline prefix",
			pattern: regexp.MustCompile(`\.Write\(\s*"\\n"\s*\+`),
			allowPath: func(rel string) bool {
				return strings.HasPrefix(rel, "internal/clioutput/")
			},
		},
		{
			name:    "no bare Write newline in product code",
			pattern: regexp.MustCompile(`\.Write\(\s*"\\n"\s*\)`),
			allowPath: func(rel string) bool {
				return strings.HasPrefix(rel, "internal/clioutput/")
			},
		},
		{
			name:    "no trailing newline glue on writes (use Block / PresentBlock / EndBlock)",
			pattern: regexp.MustCompile(`\.(?:Write|WriteRaw|WriteStderr|Block|writeStream)\([^)\n]*\+\s*"(?:\\n)+"\s*\)`),
			allowPath: func(rel string) bool {
				return strings.HasPrefix(rel, "internal/clioutput/")
			},
			allowFile: map[string]struct{}{
				"renderer_footer.go": {}, // live footer overlay counts its own lines for ANSI erase
			},
		},
		{
			name:    "section titles via Document.Section, not BoldHeading + newline",
			pattern: regexp.MustCompile(`BoldHeading\([^)]*\)\s*\+\s*"\\n`),
			allowPath: func(rel string) bool {
				return strings.HasPrefix(rel, "internal/clioutput/")
			},
		},
		{
			name:    "no retired spacing helpers (the BlockWriter owns gaps)",
			pattern: regexp.MustCompile(`\b(?:CompleteSectionGap|PresentSectionGap|EnsureTrailingSectionGap|MessageContinued|AppendFollowUpBlock|FormatSectionTitle|\w+StatusSection)\b`),
		},
		{
			name:    "no disallowed stream WithBreak helpers",
			pattern: regexp.MustCompile(`(?:Write|Format)Stream(?:Line|Status(?:Section)?)?WithBreak|FormatStreamStatusSectionWithBreak`),
			allowPath: func(rel string) bool {
				return strings.HasPrefix(rel, "internal/clioutput/")
			},
		},
	}

	for _, rel := range files {
		data, err := os.ReadFile(filepath.Join(root, rel))
		if err != nil {
			t.Fatalf("read %s: %v", rel, err)
		}
		for _, rule := range rules {
			if !rule.pattern.Match(data) {
				continue
			}
			if rule.allowPath != nil && rule.allowPath(rel) {
				continue
			}
			base := filepath.Base(rel)
			if _, ok := rule.allowFile[base]; ok {
				continue
			}
			t.Errorf("%s: violates %q", rel, rule.name)
		}
	}
}

func collectProductGoFiles(t *testing.T, root string) []string {
	t.Helper()
	var out []string
	for _, scan := range []string{"cmd", "internal"} {
		scanRoot := filepath.Join(root, scan)
		err := filepath.WalkDir(scanRoot, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() {
				return nil
			}
			if !strings.HasSuffix(path, ".go") {
				return nil
			}
			rel, err := filepath.Rel(root, path)
			if err != nil {
				return err
			}
			if skipEnforcePath(rel) {
				return nil
			}
			out = append(out, rel)
			return nil
		})
		if err != nil {
			t.Fatalf("walk %s: %v", scan, err)
		}
	}
	mainGo := filepath.Join(root, "main.go")
	if _, err := os.Stat(mainGo); err == nil {
		out = append(out, "main.go")
	}
	return out
}

func skipEnforcePath(rel string) bool {
	if strings.HasSuffix(rel, "_test.go") {
		return true
	}
	if strings.Contains(rel, string(filepath.Separator)+"testdata"+string(filepath.Separator)) {
		return true
	}
	if strings.HasSuffix(rel, "_userdata.go") {
		return true
	}
	if strings.HasPrefix(rel, "internal/lvxauth/") || strings.HasPrefix(rel, "cmd/lvx-auth/") {
		return true
	}
	return false
}
