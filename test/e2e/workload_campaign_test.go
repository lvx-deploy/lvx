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
	"slices"
	"strings"
	"time"
)

const (
	envBuildConcurrency = "LVX_E2E_AWS_BUILD_CONCURRENCY"
	envRunCampaign      = "LVX_E2E_AWS_RUN_WORKLOAD_CAMPAIGN"
	envCampaignRows     = "LVX_E2E_AWS_WORKLOAD_ROWS"
	envCampaignCommit   = "LVX_E2E_AWS_CAMPAIGN_COMMIT"
	envCampaignHash     = "LVX_E2E_AWS_CAMPAIGN_MANIFEST_SHA256"
)

// The largest approved overlap sets the project ceiling. Every concurrent
// batch must also fit that ceiling after accounting for regional usage.
func loadSharedRows(getenv func(string) string) ([]workloadMatrixSpec, workloadBudget, error) {
	var budget workloadBudget
	if n := getenv(envBuildConcurrency); n != "1" && n != "2" {
		return nil, budget, fmt.Errorf("approve a build concurrency of 1 or 2")
	}
	if strings.TrimSpace(getenv(EnvE2EAWSWorkloadManifest)) == "" || !workloadRevisionPattern.MatchString(getenv(envCampaignCommit)) ||
		getenv(EnvE2EAWSWorkloadRow) != "" || getenv(EnvE2EAWSWorkloadRevision) != "" || getenv(EnvE2EAWSRunWorkloadMatrix) != "" || getenv(EnvE2EAWSPreflightInstanceType) != "" {
		return nil, budget, fmt.Errorf("select a pinned campaign without isolated row controls")
	}
	names := strings.Split(getenv(envCampaignRows), ",")
	var specs []workloadMatrixSpec
	peakGPU, peakCPU := 0, 0
	for n, id := range names {
		if !workloadIDPattern.MatchString(id) || slices.Contains(names[:n], id) {
			return nil, budget, fmt.Errorf("expected an ordered list of distinct workload IDs")
		}
		spec, b, err := loadWorkloadRunConfig(func(key string) string {
			if key == EnvE2EAWSWorkloadRow {
				return id
			}
			return getenv(key)
		})
		if err != nil {
			return nil, budget, err
		}
		if spec.Row.Purpose != "representative-workload" || spec.ManifestSHA256 != getenv(envCampaignHash) || b.NoCeiling {
			return nil, budget, fmt.Errorf("campaign requires representative workloads, the reviewed manifest hash and a finite budget")
		}
		if spec.Row.Gated && getenv(EnvE2EAWSRequireHuggingFace) != "1" {
			return nil, budget, fmt.Errorf("gated row requires explicit credential preflight")
		}
		if n != 0 && b != budget {
			return nil, budget, fmt.Errorf("campaign budget changed")
		}
		budget = b
		peakGPU = max(peakGPU, spec.Row.MaxGPUInstances)
		peakCPU = max(peakCPU, spec.Row.MaxGVTvCPUs)
		specs = append(specs, spec)
	}
	if specs[0].MaxGPUInstances != peakGPU || specs[0].MaxGVTvCPUs != peakCPU {
		return nil, budget, fmt.Errorf("campaign ceilings must match the selected peak GPU and G/VT vCPU counts")
	}
	for i := range specs {
		specs[i].MaxGPUInstances = specs[i].Row.MaxGPUInstances
		specs[i].MaxGVTvCPUs = specs[i].Row.MaxGVTvCPUs
	}
	return specs, budget, nil
}

// The isolated regression owns the disruptive lifecycle probes. Keep
// per-hardware startup, context, privacy, measurement and overlap coverage.
func compatibilityChecks(steps []workloadStep) []workloadStep {
	steps = slices.DeleteFunc(steps, func(s workloadStep) bool {
		switch s.Name {
		case "key rate limit and restoration", "key rotation", "scale to zero and restore", "replacement operational privacy and execution dtype":
			return true
		}
		return false
	})
	for i := range steps {
		steps[i].AbortOnFailure = !localCampaignAssertion(steps[i].Name)
	}
	return steps
}

func localCampaignAssertion(name string) bool {
	return name == "context boundary" || name == "reasoning API"
}

func validateCampaignEvidence(root, dir string) error {
	if err := validateWorkloadEvidenceDirectory(dir); err != nil {
		return err
	}
	// The disposable project also lives under this checkout. Resolve parent
	// symlinks before checking the private destination.
	source, err := filepath.EvalSymlinks(root)
	if err != nil {
		return fmt.Errorf("cannot resolve campaign source")
	}
	dest, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return fmt.Errorf("cannot resolve campaign evidence")
	}
	rel, err := filepath.Rel(source, dest)
	if err != nil || filepath.IsLocal(rel) {
		return fmt.Errorf("keep campaign evidence outside the checkout")
	}
	return nil
}

type campaignPhase struct {
	Name      string
	Rows      []string
	Status    string
	ElapsedMS int64
}

type measureBuildPhase func(string, []string, func() error) error

type campaignResult struct {
	Builds                 string
	BuildConcurrency       int
	CLIHash, SidecarHash   string
	Phases                 []campaignPhase
	SetupMS, TeardownMS    int64
	Commit, ManifestSHA256 string
	Setup, Teardown        string
	Rows                   []workloadResult
}

func (r campaignResult) save(dir string) error {
	data, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return err
	}
	path := filepath.Join(dir, "campaign.json")
	if err := os.WriteFile(path+".tmp", data, 0600); err != nil {
		return err
	}
	return os.Rename(path+".tmp", path)
}

// A shared failure or an uncertain reset stops the batch. An isolated
// assertion failure stays failed even if later workloads succeed.
type campaignActions struct {
	setup    func(context.Context) error
	build    func(context.Context, []workloadMatrixSpec, measureBuildPhase) error
	row      func(context.Context, workloadMatrixSpec) (string, error)
	teardown func(context.Context) error
	save     func(campaignResult) error
}

func executeCampaign(ctx context.Context, commit string, specs []workloadMatrixSpec, budget workloadBudget, a campaignActions) (err error) {
	if len(specs) == 0 || a.setup == nil || a.build == nil || a.row == nil || a.teardown == nil || a.save == nil {
		return fmt.Errorf("incomplete campaign")
	}
	result := campaignResult{Commit: commit, ManifestSHA256: specs[0].ManifestSHA256, Setup: "NOT RUN", Builds: "NOT RUN", Teardown: "NOT RUN"}
	for _, s := range specs {
		result.Rows = append(result.Rows, workloadResult{ID: s.Row.ID, Name: s.Row.ID, Status: "NOT RUN"})
	}
	work, cancel := context.WithDeadline(ctx, budget.WorkDeadline)
	defer cancel()
	defer func() {
		// One independent reserve, even when the work context has expired.
		limit := specs[0].CleanupTimeout
		end := time.Now().Add(limit)
		if absolute := budget.WorkDeadline.Add(limit); absolute.Before(end) {
			end = absolute
		}
		cleanup, stop := context.WithDeadline(context.Background(), end)
		defer stop()
		result.Teardown = "IN PROGRESS"
		err = errors.Join(err, a.save(result))
		start := time.Now()
		teardownErr := a.teardown(cleanup)
		result.TeardownMS = time.Since(start).Milliseconds()
		result.Teardown = "PASS"
		if teardownErr != nil {
			result.Teardown = "FAIL"
		}
		err = errors.Join(err, teardownErr, a.save(result))
	}()
	gate := func() error { return errors.Join(work.Err(), budget.check(time.Now())) }
	result.Setup = "IN PROGRESS"
	if e := a.save(result); e != nil {
		return e
	}
	if e := gate(); e != nil {
		result.Setup = "BLOCKED"
		return e
	}
	start := time.Now()
	setupErr := a.setup(work)
	result.SetupMS = time.Since(start).Milliseconds()
	if setupErr != nil {
		result.Setup = "BLOCKED"
		return setupErr
	}
	result.Setup = "PASS"
	measure := func(name string, ids []string, fn func() error) error {
		if e := gate(); e != nil {
			return e
		}
		result.Phases = append(result.Phases, campaignPhase{Name: name, Rows: ids, Status: "IN PROGRESS"})
		if e := a.save(result); e != nil {
			return e
		}
		start := time.Now()
		e := fn()
		phase := &result.Phases[len(result.Phases)-1]
		phase.ElapsedMS = time.Since(start).Milliseconds()
		phase.Status = "PASS"
		if e != nil {
			phase.Status = "FAIL"
		}
		return errors.Join(e, a.save(result))
	}
	if e := gate(); e != nil {
		return e
	}
	result.Builds = "IN PROGRESS"
	if e := a.save(result); e != nil {
		return e
	}
	if e := a.build(work, specs, measure); e != nil {
		result.Builds = "BLOCKED"
		if len(result.Phases) > 0 && result.Phases[len(result.Phases)-1].Status == "FAIL" {
			result.Builds = "FAIL"
		}
		return e
	}
	result.Builds = "PASS"
	for i, s := range specs {
		if e := gate(); e != nil {
			return errors.Join(err, e)
		}
		result.Rows[i].Status = "IN PROGRESS"
		if e := a.save(result); e != nil {
			return errors.Join(err, e)
		}
		start := time.Now()
		status, rowErr := a.row(work, s)
		result.Rows[i].ElapsedMS = time.Since(start).Milliseconds()
		result.Rows[i].Status = status
		if status != "PASS" {
			err = errors.Join(err, fmt.Errorf("workload %s: %s", s.Row.ID, status))
		}
		if rowErr != nil || (status != "PASS" && status != "FAIL") {
			return errors.Join(err, rowErr)
		}
		if e := a.save(result); e != nil {
			return errors.Join(err, e)
		}
	}
	return err
}

// Only localized assertions with a verified reset may continue. Never
// convert a generator, overlap, privacy, access or cleanup failure into a pass.
func campaignRowOutcome(steps []workloadResult, runErr error) (string, error) {
	if len(steps) == 0 || steps[len(steps)-1].Name != "row cleanup and shared project verification" || steps[len(steps)-1].Status != "PASS" {
		return "BLOCKED", errors.Join(runErr, fmt.Errorf("row did not restore the shared project"))
	}
	failed := false
	for _, step := range steps {
		if step.Status == "PASS" {
			continue
		}
		if step.Status == "FAIL" && localCampaignAssertion(step.Name) {
			failed = true
			continue
		}
		return "FAIL", errors.Join(runErr, fmt.Errorf("unsafe to continue after %s", step.Name))
	}
	if failed {
		return "FAIL", nil
	}
	if runErr != nil {
		return "BLOCKED", runErr
	}
	return "PASS", nil
}
