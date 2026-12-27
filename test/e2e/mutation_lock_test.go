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
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"lvx-deploy/internal/defaults"
	"lvx-deploy/internal/repository"
)

func TestMutationCommandsRejectConcurrentOwner(t *testing.T) {
	h := NewTestHelper(t)
	h.InitProject("lock-test", "us-west-2").AssertSuccess(t)
	before := h.ReadPlanFile()
	repo := repository.NewWithPaths(filepath.Join(h.tempDir, defaults.PlanFileName), filepath.Join(h.tempDir, defaults.StateFileName))
	_, release, err := repository.BeginMutation(context.Background(), repo)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	for _, args := range [][]string{
		{"model", "add", "org/model"}, {"image", "edit", "img-missing", "--name", "changed"},
		{"service", "delete", "srv-missing", "--yes"}, {"endpoint", "restore", "ept-missing"}, {"key", "rotate", "key-missing"},
		{"project", "init", "--name", "another", "--region", "us-west-2"},
		{"project", "bootstrap"}, {"project", "edit", "--name", "changed"}, {"project", "delete", "--yes"}, {"project", "restore"},
		{"network", "foundation", "edit", "--cidr", "10.20.0.0/16"}, {"network", "edge", "waf", "enable"},
		{"credentials", "add", "dockerhub", "--username", "user"}, {"credentials", "refresh", "huggingface"}, {"credentials", "delete", "huggingface", "--yes"},
		{"plan"}, {"deploy", "--dry-run", "--yes"}, {"staging"}, {"staging", "cancel", "--all", "--yes"},
	} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			result := h.Run(args...)
			if result.ExitCode == 0 || !strings.Contains(result.Output, "project is busy") {
				t.Fatalf("command bypassed ownership: code=%d output=%s", result.ExitCode, result.Output)
			}
			if h.ReadPlanFile() != before {
				t.Fatal("contending command changed plan")
			}
		})
	}
	h.Run("version").AssertSuccess(t)
	h.Run("image", "add", "--help").AssertSuccess(t)
	if err := release(); err != nil {
		t.Fatal(err)
	}
	h.Run("project", "edit", "--name", "after-lock").AssertSuccess(t)
	if !strings.Contains(h.ReadPlanFile(), "after-lock") {
		t.Fatal("mutation after release did not save")
	}
}

func TestMutationLockReleasedAfterDeclineAndValidation(t *testing.T) {
	h, graph := setupLifecycleGraph(t, false)
	before := h.ReadPlanFile()
	h.RunWithStdin("n\n", "key", "delete", graph.keyID).AssertSuccess(t)
	if h.ReadPlanFile() != before {
		t.Fatal("declined delete changed plan")
	}
	result := h.Run("project", "edit", "--region", "not-a-region")
	if result.ExitCode == 0 {
		t.Fatal("invalid edit succeeded")
	}
	h.Run("project", "edit", "--name", "after-errors").AssertSuccess(t)
	// First initialization acquired ownership before either YAML file existed.
	empty := NewTestHelper(t)
	empty.InitProject("new-project", "us-west-2").AssertSuccess(t)
	if _, err := os.Stat(filepath.Join(empty.tempDir, defaults.MutationLockRelPath)); err != nil {
		t.Fatal(err)
	}
}

func TestMutationPromptPreventsLostPlanUpdates(t *testing.T) {
	h, graph := setupLifecycleGraph(t, false)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	first := exec.CommandContext(ctx, h.binPath, "key", "delete", graph.keyID)
	first.Dir = h.tempDir
	first.Env = commandEnv(os.Environ(), false, nil)
	input, err := first.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	defer input.Close()
	output := newOutputMarkerBuffer([]string{"Are you sure you want to delete"})
	first.Stdout = output
	first.Stderr = output
	if err := first.Start(); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- first.Wait() }()
	select {
	case <-output.ready:
	case err := <-done:
		t.Fatalf("first command exited before confirm: %v %s", err, output.String())
	case <-ctx.Done():
		t.Fatalf("waiting for confirm: %s", output.String())
	}
	h.Run("project", "edit", "--name", "second-update").AssertFailed(t).AssertContains(t, "project is busy")
	if _, err := input.Write([]byte("y\n")); err != nil {
		t.Fatal(err)
	}
	_ = input.Close()
	if err := <-done; err != nil {
		t.Fatalf("first command: %v %s", err, output.String())
	}
	h.Run("project", "edit", "--name", "second-update").AssertSuccess(t)
	repo := repository.NewWithPaths(filepath.Join(h.tempDir, defaults.PlanFileName), filepath.Join(h.tempDir, defaults.StateFileName))
	desired, err := repo.ReadPlan()
	if err != nil {
		t.Fatal(err)
	}
	if desired.Name != "second-update" || len(desired.Keys) != 0 {
		t.Fatalf("one command overwrote the other's update: name=%q keys=%+v", desired.Name, desired.Keys)
	}
}

func TestProjectDestroyIsUnavailable(t *testing.T) {
	h := NewTestHelper(t)
	h.InitProject("no-destroy", "us-west-2").AssertSuccess(t)
	before := h.ReadPlanFile()
	for _, args := range [][]string{{"project", "destroy"}, {"project", "destroy", "--yes"}} {
		result := h.Run(args...)
		if result.ExitCode == 0 {
			t.Fatalf("removed command was not rejected: args=%v output=%s", args, result.Output)
		}
	}
	if h.ReadPlanFile() != before {
		t.Fatal("removed command changed plan")
	}
}
