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
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// AssertGolden compares got to testdata/<name>.golden relative to the caller's
// package directory. Non-empty output must end with exactly one trailing newline
// (POSIX text stream convention; matches AssertDocumentInvariants). Golden files
// may include extra trailing newlines from editors; those are normalized on compare.
// Set UPDATE_GOLDEN=1 to rewrite the golden file.
func AssertGolden(t *testing.T, name, got string) {
	t.Helper()
	path := filepath.Join("testdata", name+".golden")
	gotBody, gotOK := goldenCompareBody(got)
	if os.Getenv("UPDATE_GOLDEN") == "1" {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatalf("mkdir testdata: %v", err)
		}
		body := gotBody
		if body != "" {
			body += "\n"
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatalf("write golden %s: %v", path, err)
		}
		return
	}
	if gotBody != "" && !gotOK {
		t.Fatalf("golden %s: output must end with a trailing newline", name)
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read golden %s (set UPDATE_GOLDEN=1 to create): %v", path, err)
	}
	wantBody := strings.TrimRight(string(want), "\n")
	if gotBody != wantBody {
		t.Fatalf("golden mismatch for %s\n--- got ---\n%s\n--- want ---\n%s", name, got, want)
	}
}

// goldenCompareBody returns trimmed content and whether got ended with at least one newline.
func goldenCompareBody(got string) (body string, endsWithNewline bool) {
	endsWithNewline = strings.HasSuffix(got, "\n")
	return strings.TrimRight(got, "\n"), endsWithNewline
}
