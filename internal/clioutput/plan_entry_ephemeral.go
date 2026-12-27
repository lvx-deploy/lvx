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
	"strings"
)

// normalizePlanEntryYAMLForDiff strips ephemeral deploy-intent lines (on_deploy) from YAML
// diffs and collapses delete-only intent into a removal diff. Used with
// WithDurablePlanFileShape (lvx plan Plan Diff), not post-mutation CLI output.
func normalizePlanEntryYAMLForDiff(beforeYAML, afterYAML []byte) ([]byte, []byte) {
	rawAfter := afterYAML
	beforeYAML = stripEphemeralPlanDiffLines(beforeYAML)
	afterYAML = stripEphemeralPlanDiffLines(afterYAML)
	if deleteIntentOnlyChange(rawAfter, beforeYAML, afterYAML) {
		return beforeYAML, nil
	}
	return beforeYAML, afterYAML
}

func deleteIntentOnlyChange(rawAfter, beforeStripped, afterStripped []byte) bool {
	if len(bytes.TrimSpace(beforeStripped)) == 0 {
		return false
	}
	if !bytes.Equal(bytes.TrimSpace(beforeStripped), bytes.TrimSpace(afterStripped)) {
		return false
	}
	return bytes.Contains(rawAfter, []byte("on_deploy: DELETE"))
}

func stripEphemeralPlanDiffLines(yaml []byte) []byte {
	lines := splitYAMLLines(yaml)
	if len(lines) == 0 {
		return nil
	}
	out := make([]string, 0, len(lines))
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "on_deploy:") {
			continue
		}
		out = append(out, line)
	}
	if len(out) == 0 {
		return nil
	}
	return []byte(strings.Join(out, "\n"))
}
