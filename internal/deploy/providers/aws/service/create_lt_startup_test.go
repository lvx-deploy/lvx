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

package service

import (
	"context"
	_ "embed"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

//go:embed testdata/startup_test_launcher.sh
var startupTestLauncher string

//go:embed testdata/startup_test_prelude.sh
var startupTestPrelude string

// Execute the rendered startup script against a virtual clock and fake Docker.
// In particular, a slow healthy process must survive the former 15-minute limit.
func TestServiceStartupDeadline(t *testing.T) {
	for _, tc := range []struct {
		name              string
		launches, elapsed int
		fail              bool
	}{
		{"slow", 1, 1200, false},
		{"slow_cold_restore", 1, 3000, false},
		{"crash_then_healthy", 2, 5, false},
		{"never_healthy", 1, 4500, true},
		{"always_crashes", 3, 15, true},
		{"preflight_timeout", 0, 2715, true},
		{"storage_timeout", 0, 4500, true},
		{"storage_failure", 0, 0, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			launcher := filepath.Join(dir, "launcher")
			if err := os.WriteFile(launcher, []byte(startupTestLauncher), 0700); err != nil {
				t.Fatal(err)
			}
			for _, name := range []string{"clock", "launches"} {
				if err := os.WriteFile(filepath.Join(dir, name), []byte("0"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			ud := renderTestUserData(t)
			_, startup, ok := strings.Cut(ud, "# GPU probes and inference share")
			if !ok {
				t.Fatal("missing startup block")
			}
			startup, _, ok = strings.Cut(startup, "# Usage events:")
			if !ok {
				t.Fatal("missing end of startup block")
			}
			startup = "# GPU probes and inference share" + startup
			startup = strings.ReplaceAll(startup, shellQuoteCreateLT(serviceContainerLauncher), shellQuoteCreateLT(launcher))
			startup = strings.ReplaceAll(startup, shellQuoteCreateLT("/opt/lvx/model"), shellQuoteCreateLT(dir))
			startup = strings.ReplaceAll(startup, "/tmp/lvx-run-inference-once", filepath.Join(dir, "controlled"))
			startup = strings.ReplaceAll(startup, "SECONDS", `$(<"$TEST_DIR/clock")`)
			prelude := startupTestPrelude
			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, "bash", "-c", prelude+startup)
			cmd.Env = append(os.Environ(), "TEST_DIR="+dir, "TEST_CASE="+tc.name)
			output, err := cmd.CombinedOutput()
			if (err != nil) != tc.fail {
				t.Fatalf("startup error=%v, output=%s", err, output)
			}
			for name, want := range map[string]int{"clock": tc.elapsed, "launches": tc.launches} {
				got, err := os.ReadFile(filepath.Join(dir, name))
				if err != nil || string(got) != fmt.Sprint(want) {
					t.Fatalf("%s=%s, want %d (%v); %s", name, got, want, err, output)
				}
			}
			_, err = os.Stat(filepath.Join(dir, "promoted"))
			if (err != nil) != tc.fail {
				t.Fatalf("restart policy promotion error=%v; %s", err, output)
			}
		})
	}
}

func TestModelStoragePreparation(t *testing.T) {
	python, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("python3 is required for checkpoint-reader tests")
	}
	cmd := exec.Command(python, "-B", "warm_model_storage_test.py")
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("model storage tests: %v\n%s", err, output)
	}
}
