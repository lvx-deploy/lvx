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
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

const example = `schema_version: 1
catalog_revision: 7 # keep
model_rules: [{id: family}]
build_fixes:
  - id: fix
    automatic: true
    inference:
      runtime_args: {limit: "128", scale: "1.0"}
`

func TestChanges(t *testing.T) {
	base, rev, err := parse([]byte(example), true)
	if err != nil || rev != 7 {
		t.Fatalf("base: %v %d", err, rev)
	}
	for _, tc := range []struct {
		name, from, to string
		changed        bool
	}{
		{"comments", "id: fix", "id: fix # example", false},
		{"model rule", "family", "new-family", false},
		{"format", "limit: \"128\", scale: \"1.0\"", "scale: '1.0', limit: 128", false},
		{"value", "128", "64", true},
		{"opaque argument", `"1.0"`, "1.00", true},
		{"automatic", "automatic: true", "automatic: false", true},
		{"new fix", "build_fixes:", "build_fixes:\n  - id: another", true},
		{"remove fix", strings.Split(example, "build_fixes:")[1], " []\n", true},
		{"evidence", "id: fix", "id: fix\n    reason: New evidence", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			next, _, err := parse([]byte(strings.Replace(example, tc.from, tc.to, 1)), false)
			if err != nil || reflect.DeepEqual(base.Fixes, next.Fixes) == tc.changed {
				t.Fatalf("unexpected comparison %v, %v", next.Fixes, err)
			}
		})
	}
}

func TestInvalidRevision(t *testing.T) {
	for _, bad := range []string{"0", "-1", "null", "7.5", "007", "'7'", "18446744073709551616", "x"} {
		if _, _, err := parse([]byte(strings.Replace(example, "7 # keep", bad, 1)), false); err == nil {
			t.Errorf("accepted %s", bad)
		}
	}
	legacy := strings.Replace(example, "catalog_revision: 7 # keep\n", "", 1)
	if _, rev, err := parse([]byte(legacy), true); err != nil || rev != 0 {
		t.Fatalf("initial revision: %d %v", rev, err)
	}
	for _, bad := range []string{legacy, example + "---\n{}\n", example + "catalog_revision: 8\n", "catalog_revision: 1\n", example + "["} {
		if _, _, err := parse([]byte(bad), false); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
}

func TestStagedCatalogHook(t *testing.T) {
	// Use the real tracked hook and a throwaway index, including a catalog-only
	// commit with a different unstaged version of the same file.
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	t.Chdir(dir)
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_DIR", filepath.Join(dir, ".git"))
	t.Setenv("GIT_WORK_TREE", dir)
	t.Setenv("GIT_INDEX_FILE", filepath.Join(dir, ".git", "index"))
	t.Setenv("GOWORK", "off")
	t.Setenv("GOPROXY", "off")
	git := func(args ...string) string {
		t.Helper()
		out, err := exec.Command("git", args...).CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return string(out)
	}
	write := func(name, body string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(name), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(name, []byte(body), 0644); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"go.mod", "go.sum", "scripts/catalog-revision/main.go", "scripts/hooks/pre-commit"} {
		data, err := os.ReadFile(filepath.Join(root, name))
		if err != nil {
			t.Fatal(err)
		}
		write(name, string(data))
	}
	if err := os.Chmod("scripts/hooks/pre-commit", 0755); err != nil {
		t.Fatal(err)
	}
	git("init", "-q")
	git("config", "user.name", "Catalog Test")
	git("config", "user.email", "test@example.invalid")
	write(path, example)
	git("add", path)
	git("commit", "-qm", "base")
	git("config", "core.hooksPath", "scripts/hooks")
	change := strings.Replace(example, "128", "64", 1)
	bumped := strings.Replace(change, "7 # keep", "8 # keep", 1)
	write(path, change)
	git("add", path)
	write(path, "# unstaged\n"+strings.Replace(change, "64", "32", 1))
	if err := run([]string{"check", "HEAD"}); err == nil || !strings.Contains(err.Error(), "without increasing") {
		t.Fatalf("missed conflict: %v", err)
	}
	if got := git("show", ":"+path); got != change {
		t.Fatal("check modified staged file")
	}
	if err := run([]string{"bump"}); err != nil {
		t.Fatal(err)
	}
	if err := run([]string{"check"}); err != nil {
		t.Fatal(err)
	}
	git("commit", "-qm", "retry bump")
	if got := git("show", "HEAD:"+path); got != bumped {
		t.Fatalf("wrong commit after re-running the hook:\n%s", got)
	}
	if got, err := os.ReadFile(path); err != nil || string(got) != "# unstaged\n"+strings.Replace(bumped, "64", "32", 1) {
		t.Fatalf("unstaged changes lost: %s %v", got, err)
	}
	git("add", path)
	git("commit", "-qm", "catalog only")
	if got := git("show", "HEAD:"+path); !strings.Contains(got, "catalog_revision: 9 # keep") {
		t.Fatalf("hook missed catalog-only commit: %s", got)
	}
	if err := run([]string{"check", "HEAD~2"}); err != nil {
		t.Fatalf("multiple commits: %v", err)
	}
	onlyRules := strings.Replace(git("show", "HEAD:"+path), "family", "another-family", 1)
	write(path, onlyRules)
	git("add", path)
	git("commit", "-qm", "model rules only")
	if got := git("show", "HEAD:"+path); got != onlyRules {
		t.Fatalf("model rule edits changed the revision: %s", got)
	}
	// A conflicting unstaged revision must not be overwritten or staged.
	staged := strings.Replace(onlyRules, "automatic: true", "automatic: false", 1)
	write(path, staged)
	git("add", path)
	working := strings.Replace(staged, "9 # keep", "21 # keep", 1)
	write(path, working)
	if err := run([]string{"bump"}); err == nil {
		t.Fatal("expected an error for conflicting revision lines")
	}
	if got, err := os.ReadFile(path); err != nil || string(got) != working || git("show", ":"+path) != staged {
		t.Fatal("conflicting revision modified the index or working copy")
	}
	write(path, example)
	git("add", path)
	for _, mode := range []string{"check", "bump"} {
		if err := run([]string{mode}); err == nil || !strings.Contains(err.Error(), "decreased") {
			t.Fatalf("missed decrease: %v", err)
		}
	}
}
