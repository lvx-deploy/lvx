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

package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"lvx-deploy/internal/defaults"
)

func TestPlanIOFailuresExitNonzeroOnce(t *testing.T) {
	for _, kind := range []string{"missing", "malformed", "unreadable"} {
		t.Run(kind, func(t *testing.T) {
			h := NewTestHelper(t)
			path := filepath.Join(h.tempDir, defaults.PlanFileName)
			if kind == "malformed" {
				if err := os.WriteFile(path, []byte("name: [unterminated\n"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			if kind == "unreadable" {
				if err := os.Mkdir(path, 0700); err != nil {
					t.Fatal(err)
				}
			}
			commands := [][]string{{"project", "edit", "--name", "changed"}, {"network", "edge", "add"}, {"credentials", "add", "huggingface"}, {"model", "delete", "mdl-missing", "--yes"}}
			if kind != "missing" {
				commands = append(commands, []string{"project", "init", "--name", "new", "--region", "us-west-2"})
			}
			for _, args := range commands {
				t.Run(strings.Join(args, " "), func(t *testing.T) {
					result := h.Run(args...)
					if result.ExitCode == 0 {
						t.Fatalf("repository failure exited successfully: %s", result.Output)
					}
					if strings.Count(result.Output, "[✗]") != 1 {
						t.Fatalf("error should be shown once: %s", result.Output)
					}
					if kind == "malformed" && !strings.Contains(result.Output, "yaml:") {
						t.Fatalf("lost parser error: %s", result.Output)
					}
					if kind == "missing" && !strings.Contains(result.Output, "lvx-plan.yaml not found") {
						t.Fatalf("lost missing-file error: %s", result.Output)
					}
				})
			}
		})
	}
}
