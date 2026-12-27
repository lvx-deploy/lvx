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

package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCollect(t *testing.T) {
	root := t.TempDir()
	sub := filepath.Join(root, "subpackage")
	if err := os.Mkdir(sub, 0755); err != nil {
		t.Fatal(err)
	}
	for path, text := range map[string]string{
		"LICENSE.txt": "common license", "NOTICE": "module attribution",
		"subpackage/LICENSE": "common license", "subpackage/notice.go": "package code",
	} {
		if err := os.WriteFile(filepath.Join(root, path), []byte(text), 0644); err != nil {
			t.Fatal(err)
		}
	}
	pkg := fmt.Sprintf(`{"Dir":%q,"Module":{"Path":"example.org/lib","Version":"v1.0.0","Dir":%q}}`, sub, root)
	data, err := collect(strings.NewReader(pkg+pkg), "")
	if err != nil {
		t.Fatal(err)
	}
	out := string(data)
	for _, want := range []string{"example.org/lib@v1.0.0 / LICENSE.txt", "subpackage/LICENSE", "common license", "module attribution"} {
		if strings.Count(out, want) != 1 {
			t.Errorf("expected %q once in %q", want, out)
		}
	}
	if strings.Contains(out, root) || strings.Contains(out, "package code") {
		t.Fatalf("unexpected paths or source in notices: %s", out)
	}
	if err := os.Remove(filepath.Join(root, "LICENSE.txt")); err != nil {
		t.Fatal(err)
	}
	if _, err := collect(strings.NewReader(pkg), ""); err == nil || !strings.Contains(err.Error(), "missing license") {
		t.Fatalf("missing module license accepted: %v", err)
	}
}
