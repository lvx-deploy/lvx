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
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"lvx-deploy/internal/defaults"
	"lvx-deploy/internal/repository"
)

const recoveryFirstStep = "default scheduler failure and diagnosis"

func recoveryStarted(dir string, started time.Time) bool {
	data, err := os.ReadFile(filepath.Join(dir, "progress.jsonl"))
	if err != nil {
		return false
	}
	var first struct{ Step, Status, Time string }
	if json.NewDecoder(strings.NewReader(string(data))).Decode(&first) != nil || first.Step != recoveryFirstStep || first.Status != "RUNNING" {
		return false
	}
	at, err := time.Parse(time.RFC3339, first.Time)
	return err == nil && !at.Before(started) && !at.After(time.Now())
}

// Persist only trusted stage names and outcomes. Do not wait for the final
// report or include worker output, credentials, or resource identifiers.
func recoveryEvent(dir, step, status string) error {
	f, err := os.OpenFile(filepath.Join(dir, "progress.jsonl"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	defer f.Close()
	if err := json.NewEncoder(f).Encode(map[string]string{
		"time": time.Now().UTC().Format(time.RFC3339), "step": step, "status": status,
	}); err != nil {
		return err
	}
	return f.Sync()
}

func recordWorkloadStep(step workloadStep, cleanup bool, report func(string, string) error) workloadStep {
	run := step.Run
	step.Run = func(ctx context.Context) error {
		start := report(step.Name, "RUNNING")
		if start != nil && !cleanup {
			return start
		}
		err := run(ctx)
		status := "PASS"
		if err != nil {
			status = "FAIL"
		}
		if err == errResetSSO || errors.Is(err, errActiveExpired) {
			status = "BLOCKED"
		}
		end := report(step.Name, status)
		if start == nil && end == nil {
			return err
		}
		return errors.Join(start, err, end)
	}
	return step
}

// TestInferenceRecoveryCleanupAWS is a separate, cleanup-only entry point for
// the macOS watchdog. It never starts the qualification scenario or a new run.
func TestInferenceRecoveryCleanupAWS(t *testing.T) {
	skipUnlessLiveAWS(t)
	requireLiveAWSScenario(t, "LVX_E2E_AWS_RUN_RECOVERY_CLEANUP")
	if liveAWSScenarioOptedIn(os.Getenv, "LVX_E2E_AWS_RUN_INFERENCE_RECOVERY") || liveAWSScenarioOptedIn(os.Getenv, EnvE2EAWSRunWorkloadMatrix) {
		t.Fatal("cleanup must run alone")
	}
	spec, budget, err := loadWorkloadRunConfig(os.Getenv)
	if err != nil || validateRecoveryScope(spec, budget) != nil {
		t.Fatal("invalid recovery scope")
	}
	deadline := budget.WorkDeadline.Add(spec.CleanupTimeout)
	if !time.Now().Before(deadline) || time.Now().Before(budget.Started) {
		t.Fatal("outside approved cleanup interval")
	}
	if !recoveryStarted(os.Getenv(EnvE2EAWSWorkloadEvidence), budget.Started) {
		t.Fatal("missing progress for this recovery run")
	}
	ctx, cancel := context.WithDeadline(context.Background(), deadline)
	defer cancel()
	root, err := livePreflightSourceRoot()
	if err != nil {
		t.Fatal("candidate root unavailable")
	}
	cfg, err := loadLiveScenarioPreflightConfig(root, os.Getenv)
	if err != nil {
		t.Fatal("invalid project scope")
	}
	project, err := loadLiveAWSProject(cfg.ProjectDir, cfg.ExpectedProjectID)
	if err != nil || project.Name != cfg.ExpectedProjectName || project.Profile != cfg.ExpectedProfile ||
		project.Region != cfg.ExpectedRegion || project.AccountID != cfg.ExpectedAccountID ||
		validateLiveWorkspace(root, project.Dir, project.ProjectID, project.Name) != nil {
		t.Fatal("disposable project binding mismatch")
	}
	runner := execLiveProcessRunner{}
	scope := liveInventoryScope{ProjectID: project.ProjectID, Profile: project.Profile, Region: project.Region}
	base, err := liveAWSInventoryBaseArgs(scope)
	if err != nil {
		t.Fatal("invalid inventory scope")
	}
	args := append([]string{"sts", "get-caller-identity", "--query", "Account", "--output", "json"}, base...)
	data, err := runner.Run(ctx, "aws", args...)
	var account string
	if err != nil || json.Unmarshal(data, &account) != nil || account != project.AccountID {
		t.Fatal("cannot verify cleanup account")
	}
	cli := os.Getenv("LVX_E2E_AWS_RECOVERY_CLI")
	if !filepath.IsAbs(cli) || filepath.Clean(cli) != filepath.Join(filepath.Dir(root), "lvx") {
		t.Fatal("expected frozen CLI")
	}
	isolateRecoveryCatalog(t)
	h := &TestHelper{t: t, tempDir: project.Dir, binPath: cli}
	repo := repository.NewWithPaths(filepath.Join(project.Dir, defaults.PlanFileName), filepath.Join(project.Dir, defaults.StateFileName))
	if err := cleanupWorkloadProject(ctx, h, repo, runner, scope, account, concurrentImageIdentity{}, concurrentServiceIdentity{}); err != nil {
		t.Fatal("cleanup or absence check failed")
	}
	t.Log("Verified scoped recovery cleanup")
}

func TestRecoveryStarted(t *testing.T) {
	dir := t.TempDir()
	now := time.Now().Truncate(time.Second)
	if recoveryStarted(dir, now) {
		t.Fatal("missing progress accepted")
	}
	if err := recoveryEvent(dir, recoveryFirstStep, "RUNNING"); err != nil {
		t.Fatal(err)
	}
	if !recoveryStarted(dir, now) || recoveryStarted(dir, now.Add(time.Hour)) {
		t.Fatal("incorrect approval window")
	}
}

func TestRecoveryProgress(t *testing.T) {
	dir := t.TempDir()
	step := workloadStep{Name: "same image retry", Run: func(context.Context) error { return fmt.Errorf("private-error") }}
	record := func(dir string, step workloadStep, cleanup bool) workloadStep {
		return recordWorkloadStep(step, cleanup, func(name, status string) error { return recoveryEvent(dir, name, status) })
	}
	if record(dir, step, false).Run(t.Context()) == nil {
		t.Fatal("lost failure")
	}
	path := filepath.Join(dir, "progress.jsonl")
	data, err := os.ReadFile(path)
	if err != nil || strings.Contains(string(data), "private-error") {
		t.Fatal("unsafe progress")
	}
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	if len(lines) != 2 {
		t.Fatal("expected start and end")
	}
	for i, status := range []string{"RUNNING", "FAIL"} {
		var event map[string]string
		if json.Unmarshal([]byte(lines[i]), &event) != nil || event["step"] != step.Name || event["status"] != status || event["time"] == "" {
			t.Fatal("wrong progress record")
		}
	}
	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatal("progress must stay private")
	}
	called := false
	step.Run = func(context.Context) error { called = true; return nil }
	missing := filepath.Join(dir, "missing")
	if record(missing, step, false).Run(t.Context()) == nil || called {
		t.Fatal("work started without durable progress")
	}
	if record(missing, step, true).Run(t.Context()) == nil || !called {
		t.Fatal("missing progress must not block cleanup")
	}
}
