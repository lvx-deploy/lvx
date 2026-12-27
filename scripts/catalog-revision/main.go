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

// Command catalog-revision compares the staged Community build fixes with a
// Git revision. It never signs or publishes a snapshot.
package main

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"log"
	"math"
	"os"
	"os/exec"
	"reflect"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

const path = "internal/catalog/inference-configs.yaml"

func main() {
	log.SetFlags(0)
	if err := run(os.Args[1:]); err != nil {
		log.Fatal(err)
	}
}

// Decode independently of the CLI's embedded catalog. The working copy may
// contain unrelated unstaged edits. Runtime values are opaque strings, so
// 1.0 and 1.00 must remain distinguishable even if written without quotes.
type buildFix struct {
	Automatic bool `yaml:"automatic"`
	Inference struct {
		Args  map[string]string `yaml:"runtime_args"`
		Other map[string]any    `yaml:",inline"`
	} `yaml:"inference"`
	Fields map[string]any `yaml:",inline"`
}

type snapshot struct {
	Revision yaml.Node  `yaml:"catalog_revision"`
	Fixes    []buildFix `yaml:"build_fixes"`
}

func parse(data []byte, base bool) (snapshot, uint64, error) {
	var s snapshot
	dec := yaml.NewDecoder(bytes.NewReader(data))
	if err := dec.Decode(&s); err != nil {
		return s, 0, err
	}
	if dec.Decode(new(any)) != io.EOF || s.Fixes == nil {
		return s, 0, errors.New("expected one YAML document with a build_fixes sequence")
	}
	// The commit before the first versioned catalog had no revision field.
	if base && s.Revision.Kind == 0 {
		return s, 0, nil
	}
	n := s.Revision
	rev, err := strconv.ParseUint(n.Value, 10, 64)
	if err != nil || rev == 0 || n.Tag != "!!int" || strconv.FormatUint(rev, 10) != n.Value {
		return s, 0, errors.New("catalog_revision must be a positive decimal integer")
	}
	return s, rev, nil
}

func run(args []string) error {
	if len(args) < 1 || len(args) > 2 || (args[0] != "bump" && args[0] != "check") {
		return errors.New("usage: go run ./scripts/catalog-revision <bump|check> [base-ref]")
	}
	base := "HEAD"
	if len(args) == 2 {
		base = args[1]
	}
	if base == "" || strings.HasPrefix(base, "-") || strings.Contains(base, ":") {
		return errors.New("invalid catalog base revision")
	}
	before, err := exec.Command("git", "cat-file", "blob", base+":"+path).Output()
	if err != nil {
		return fmt.Errorf("cannot read %s at %s. Fetch the base revision first: %w", path, base, err)
	}
	staged, err := exec.Command("git", "cat-file", "blob", ":"+path).Output()
	if err != nil {
		return fmt.Errorf("cannot read staged %s: %w", path, err)
	}
	old, previous, err := parse(before, true)
	if err != nil {
		return fmt.Errorf("base catalog: %w", err)
	}
	next, current, err := parse(staged, false)
	if err != nil {
		return fmt.Errorf("staged catalog: %w", err)
	}
	if current < previous {
		return fmt.Errorf("catalog_revision decreased from %d to %d. Reconcile the staged catalog with %s", previous, current, base)
	}
	// A branch may contain several already-versioned changes. Re-running the
	// hook after a failed commit must not bump a second time.
	if current > previous || reflect.DeepEqual(old.Fixes, next.Fixes) {
		return nil
	}
	if current == math.MaxUint64 {
		return errors.New("catalog_revision cannot increase beyond uint64")
	}
	if args[0] == "check" {
		return fmt.Errorf("build_fixes changed without increasing catalog_revision above %d. Reconcile with the base, stage %s and run go run ./scripts/catalog-revision bump %s", previous, path, base)
	}
	if err := bump(staged, next.Revision, current+1); err != nil {
		return err
	}
	log.Printf("Community catalog revision increased to %d.", current+1)
	return nil
}

// Apply just the revision line to each copy. Never git add the whole file,
// which could pull an unrelated working-tree change into this commit.
func bump(staged []byte, n yaml.Node, rev uint64) error {
	lines := bytes.Split(staged, []byte("\n"))
	line := string(lines[n.Line-1])
	start := n.Column - 1
	if n.Style != 0 || start >= len(line) || strings.TrimSpace(line[:start]) != "catalog_revision:" || !strings.HasPrefix(line[start:], n.Value) {
		return errors.New("use a plain 'catalog_revision: <number>' line for automatic updates")
	}
	replacement := line[:start] + strconv.FormatUint(rev, 10) + line[start+len(n.Value):]
	patch := fmt.Sprintf("--- a/%s\n+++ b/%s\n@@ -%d +%d @@\n-%s\n+%s\n", path, path, n.Line, n.Line, line, replacement)
	apply := func(extra ...string) error {
		cmd := exec.Command("git", append([]string{"apply", "--unidiff-zero", "--whitespace=nowarn"}, extra...)...)
		cmd.Stdin = strings.NewReader(patch)
		if out, err := cmd.CombinedOutput(); err != nil {
			return fmt.Errorf("cannot update catalog_revision. Check the staged and unstaged revision lines: %w: %s", err, bytes.TrimSpace(out))
		}
		return nil
	}
	if err := apply("--check"); err != nil {
		return err
	}
	if err := apply("--cached"); err != nil {
		return err
	}
	return apply()
}
