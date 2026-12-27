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
)

// AssertDocumentInvariants checks spacing rules for line-oriented CLI documents
// (plan, preflight, audit, prune). See layout.go trailing-only contract.
func AssertDocumentInvariants(t *testing.T, name, doc string) {
	t.Helper()
	if strings.TrimSpace(doc) == "" {
		return
	}
	if strings.HasPrefix(doc, "\n") {
		t.Errorf("%s: document must not start with a blank line", name)
	}
	if strings.Contains(doc, "\n\n\n") {
		t.Errorf("%s: document contains stacked blank lines (\\n\\n\\n)", name)
	}
	if !strings.HasSuffix(doc, "\n") {
		t.Errorf("%s: document must end with a trailing newline", name)
	}
	for i, line := range strings.Split(doc, "\n") {
		if strings.TrimRight(line, " \t") != line {
			t.Errorf("%s: line %d has trailing whitespace: %q", name, i+1, line)
		}
	}
}
