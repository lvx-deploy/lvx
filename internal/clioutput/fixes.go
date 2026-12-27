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

// FixEntry is one named remediation block in a Fixes section (preflight, bootstrap, credentials).
type FixEntry struct {
	Name string
	Fix  string
	Kind CheckboxKind // CheckboxFail or CheckboxWarn
}

// FormatFixesBody renders the Fixes section body as a numbered list; fix text is indented.
func FormatFixesBody(sty *styles.Styles, entries []FixEntry) string {
	_ = sty
	if len(entries) == 0 {
		return ""
	}
	var lines []string
	n := 0
	for _, e := range entries {
		name := strings.TrimSpace(e.Name)
		fix := strings.TrimSpace(e.Fix)
		if name == "" || fix == "" {
			continue
		}
		n++
		if n > 1 {
			lines = append(lines, "")
		}
		lines = append(lines, fmt.Sprintf("%d. %s", n, name))
		lines = append(lines, "")
		for _, fixLine := range strings.Split(fix, "\n") {
			fixLine = strings.TrimRight(fixLine, " \t")
			if fixLine == "" {
				if len(lines) > 0 && lines[len(lines)-1] != "" {
					lines = append(lines, "")
				}
				continue
			}
			lines = append(lines, "    "+fixLine)
		}
	}
	return strings.Join(lines, "\n")
}
