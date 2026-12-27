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

import "strings"

const detailContinuationIndent = "\n    "

// PlainMultilineDetails reverses DetailLines indentation for reuse in confirm prompts,
// which apply their own continuation indent via FormatConfirmWarningPrompt.
func PlainMultilineDetails(details string) string {
	details = strings.TrimSpace(details)
	if details == "" {
		return ""
	}
	return strings.ReplaceAll(details, detailContinuationIndent, "\n")
}

// DetailLines formats catalog Message Details for console output.
// The first line is printed as-is; each further line is prefixed with a newline and four spaces.
// Pass an empty continuation line for a blank row (left unindented: no trailing whitespace).
func DetailLines(first string, rest ...string) string {
	if len(rest) == 0 {
		return first
	}
	var b strings.Builder
	b.WriteString(first)
	for _, line := range rest {
		if line == "" {
			b.WriteString("\n")
			continue
		}
		b.WriteString(detailContinuationIndent)
		b.WriteString(line)
	}
	return b.String()
}
