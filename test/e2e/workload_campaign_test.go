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
		if spec.Row.Purpose != "representative-workload" || spec.ManifestSHA256 != getenv(envCampaignHash) {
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
	return validateCampaignDirectory(root, dir, true)
}

func validateCampaignDirectory(root, dir string, empty bool) error {
	if err := validatePrivateEvidence(dir, empty); err != nil {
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
	Savepoint       *campaignPause `json:",omitempty"`
	Pause           *campaignPause `json:",omitempty"`
	PreviousAttempt string         `json:",omitempty"`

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
	f, err := os.CreateTemp(dir, ".campaign-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(data)
	if err = errors.Join(err, f.Sync(), f.Close()); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

// A shared failure or an uncertain reset stops the batch. An isolated
// assertion failure stays failed even if later workloads succeed.
type campaignActions struct {
	pauseCapacity     bool
	owner             *sharedWorkloadProject
	previous          *campaignResult
	snapshot          func(string) (*campaignPause, error)
	deferVerification bool
	cleanupOnly       bool
	retain            string
	beforeService     func(context.Context) error
	checkpoint        func(context.Context, string) (*campaignPause, error)
	setup             func(context.Context) error
	build             func(context.Context, []workloadMatrixSpec, measureBuildPhase) error
	row               func(context.Context, workloadMatrixSpec) (string, error)
	teardown          func(context.Context) error
	save              func(campaignResult) error
}

func executeCampaign(ctx context.Context, commit string, specs []workloadMatrixSpec, budget workloadBudget, a campaignActions) (err error) {
	if len(specs) == 0 || a.setup == nil || a.build == nil || a.row == nil || a.teardown == nil || a.save == nil {
		return fmt.Errorf("incomplete campaign")
	}
	result := campaignResult{Commit: commit, ManifestSHA256: specs[0].ManifestSHA256, Setup: "NOT RUN", Builds: "NOT RUN", Teardown: "NOT RUN"}
	if a.owner != nil {
		result.BuildConcurrency = a.owner.concurrency
	}
	for _, s := range specs {
		result.Rows = append(result.Rows, workloadResult{ID: s.Row.ID, Name: s.Row.ID, Status: "NOT RUN"})
	}
	work, cancel := budget.workContext(ctx)
	defer cancel()
	built, served := 0, 0
	var prior *campaignPause
	held := false
	ssoPause := pauseOnSSO(a.retain) && a.checkpoint != nil
	if ssoPause && a.beforeService == nil {
		return fmt.Errorf("missing session preflight")
	}
	if a.previous != nil {
		// An abort just after verified handoff still owns final teardown.
		if e := errors.Join(work.Err(), budget.check(time.Now())); e != nil {
			if _, controlErr := budget.pauseRequested(false); controlErr != errOperatorAbort {
				return e
			}
		}
		result = *a.previous
		if e := validatePauseHistory(result, specs); e != nil {
			return e
		}
		// The save callback may replace the same result supplied as previous.
		prior = result.Pause
		served = result.Pause.Served
		built = served + result.Pause.Built
		// The live handoff reverified the reset before claiming the checkpoint.
		// Preserve the original blocked result in prior-campaign.json.
		result.Rows = slices.Clone(result.Rows)
		if !a.cleanupOnly && result.Pause.Reason == pauseResetSSO {
			result.Rows[served-1].Status = "PASS"
		}
		if result.Pause.Change != nil || ((result.Pause.Active != nil || result.Pause.Reason == saveCapacity) && !a.cleanupOnly) {
			result.Savepoint = result.Pause
		}
		result.Pause = nil
		// Claim the checkpoint before any mutation. A failed claim leaves it available.
		if e := a.save(result); e != nil {
			return e
		}
	} else if a.cleanupOnly {
		return fmt.Errorf("cleanup requires a paused campaign")
	}
	defer func() {
		if result.Pause != nil || held {
			return
		}
		result.Savepoint = nil
		err = errors.Join(err, budget.sealWindow())
		// One independent reserve, even when the work context has expired.
		limit := specs[0].CleanupTimeout
		end := time.Now().Add(limit)
		if absolute := budget.current().WorkDeadline.Add(limit); absolute.Before(end) {
			end = absolute
		}
		cleanup, stop := context.WithDeadline(context.Background(), end)
		defer stop()
		result.Teardown = "IN PROGRESS"
		if a.owner != nil && a.owner.repo != nil {
			c := a.owner
			cp := c.change
			if cp == nil || cp.Reason != saveCleanup {
				var e error
				cp, e = c.newChange(saveCleanup, "cleanup requested")
				if e != nil {
					err = errors.Join(err, e)
					cp = nil
				}
			}
			if cp != nil {
				err = errors.Join(err, c.recordChange(cp, cp.Change.Phase))
			} else {
				c.change = nil
			}
		}
		err = errors.Join(err, a.save(result))
		start := time.Now()
		teardownErr := a.teardown(cleanup)
		result.TeardownMS = time.Since(start).Milliseconds()
		if teardownErr == nil {
			result.Savepoint = nil
		}
		result.Teardown = "PASS"
		if teardownErr != nil {
			result.Teardown = "FAIL"
		}
		err = errors.Join(err, teardownErr, a.save(result))
	}()
	if a.owner != nil {
		a.owner.publish = func(point *campaignPause) error {
			if point != nil {
				point.Budget, point.Served = budget.current(), served
				check := result
				check.Pause = point
				check.BuildConcurrency = a.owner.concurrency
				if e := validatePauseHistory(check, specs); e != nil {
					return e
				}
			}
			result.Savepoint = point
			return a.save(result)
		}
	}
	gate := func() error { return errors.Join(work.Err(), budget.check(time.Now())) }
	if a.cleanupOnly {
		return nil
	}
	setupNeeded := prior == nil || prior.Reason == saveSetup
	if setupNeeded {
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
		if errors.Is(setupErr, errActiveExpired) && a.owner != nil && a.owner.holdActive && ssoPause && result.Savepoint != nil && result.Savepoint.Reason == saveSetup && gate() == nil {
			if e := budget.sealWindow(); e != nil {
				return errors.Join(setupErr, e)
			}
			held = true
			return errors.Join(setupErr, errActiveHeld)
		}
		if setupErr != nil {
			result.Setup = "BLOCKED"
			return setupErr
		}
		result.Setup = "PASS"
	}
	pause := func(reason string, cause error) error {
		if e := gate(); e != nil {
			return errors.Join(cause, e)
		}
		if a.checkpoint == nil {
			return errors.Join(cause, fmt.Errorf("missing idle verification"))
		}
		cp, e := a.checkpoint(work, reason)
		if e != nil || cp == nil {
			return errors.Join(cause, e, fmt.Errorf("cannot verify idle campaign for retention"))
		}
		if e := gate(); e != nil {
			return errors.Join(cause, e)
		}
		if e := budget.sealWindow(); e != nil {
			return errors.Join(cause, e)
		}
		cp.Budget = budget.current()
		cp.Served = served
		result.Savepoint = nil
		result.Pause = cp
		if e := validatePauseHistory(result, specs); e != nil {
			result.Pause = nil
			return errors.Join(cause, e)
		}
		if e := a.save(result); e != nil {
			result.Pause = nil
			return errors.Join(cause, e)
		}
		return errors.Join(cause, errCampaignPaused)
	}
	// The current savepoint is valid only between mutations. The next intent
	// invalidates it on disk before the corresponding action may start.
	snapshot := func(reason string) error {
		if a.snapshot == nil {
			return a.save(result)
		}
		cp, e := a.snapshot(reason)
		if e != nil || cp == nil {
			return errors.Join(e, fmt.Errorf("cannot bind campaign savepoint"))
		}
		cp.Budget, cp.Served = budget.current(), served
		check := result
		check.Pause = cp
		if e = validatePauseHistory(check, specs); e != nil {
			return e
		}
		result.Savepoint = cp
		return a.save(result)
	}
	hold := func(cause error) error {
		if !a.deferVerification || !ssoPause || result.Savepoint == nil || result.Savepoint.Built == 0 || !errors.Is(cause, errReadExpired) {
			return cause
		}
		point, e := a.snapshot(result.Savepoint.Reason)
		if e != nil || point == nil || point.Binding != result.Savepoint.Binding || point.Built != result.Savepoint.Built {
			return errors.Join(cause, e, fmt.Errorf("cannot confirm unchanged local recovery state"))
		}
		if e := gate(); e != nil {
			return errors.Join(cause, e)
		}
		if e := budget.sealWindow(); e != nil {
			return errors.Join(cause, e)
		}
		if e := a.save(result); e != nil {
			return errors.Join(cause, e)
		}
		held = true
		return errors.Join(cause, errVerificationPending)
	}
	if setupNeeded {
		if a.owner != nil {
			a.owner.change = nil
		}
		if e := snapshot(saveNetwork); e != nil {
			return e
		}
		if stop, e := budget.pauseRequested(false); e != nil {
			return e
		} else if stop && a.snapshot != nil {
			return pause(saveNetwork, nil)
		}
	} else if a.snapshot != nil && prior.Active == nil && prior.Change == nil && prior.Reason != saveCapacity {
		reason := prior.Reason
		switch {
		case served > 0:
			reason = saveReset
		case reason == saveStage || reason == saveNetwork:
		default:
			reason = saveVerified
		}
		if e := snapshot(reason); e != nil {
			return e
		}
	}
	measure := func(name string, ids []string, fn func() error) error {
		if e := gate(); e != nil {
			return e
		}
		if (name == phaseStage || name == phaseImages) && (result.Savepoint == nil || result.Savepoint.Active == nil) {
			result.Savepoint = nil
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
			if errors.Is(e, errActiveExpired) || e == errWorkerCapacity || e == errCapacityPause {
				phase.Status = "BLOCKED"
			}
		}
		if e == nil {
			switch name {
			case phaseStage:
				return snapshot(saveStage)
			case phaseImages:
				return snapshot(saveImages)
			case phaseVerify:
				return snapshot(saveVerified)
			}
		}
		if saveErr := a.save(result); saveErr != nil {
			return fmt.Errorf("phase result (%v): %w", e, saveErr)
		}
		return e
	}
	if e := gate(); e != nil {
		return e
	}
	holdActive := func(cause error) error {
		cp := result.Savepoint
		if a.owner == nil || !a.owner.holdActive || !ssoPause || cp == nil || (cp.Active == nil && (cp.Change == nil || cp.Reason != saveRemoval)) || !errors.Is(cause, errActiveExpired) {
			return cause
		}
		if e := gate(); e != nil {
			return errors.Join(cause, e)
		}
		if cp.Change != nil {
			p, s, e := a.owner.read()
			if e != nil || cp.Binding != activeDigest(cp.Change) || a.owner.checkChange(cp, p, s) != nil {
				return errors.Join(cause, fmt.Errorf("row deletion scope changed"))
			}
		} else {
			binding, e := a.owner.boundFiles(a.owner.campaignDir, cp.Active)
			if e != nil || binding != cp.Binding {
				return errors.Join(cause, fmt.Errorf("active checkpoint changed"))
			}
		}
		if e := budget.sealWindow(); e != nil {
			return errors.Join(cause, e)
		}
		if e := a.save(result); e != nil {
			return errors.Join(cause, e)
		}
		held = true
		return errors.Join(cause, errActiveHeld)
	}
	if built < len(specs) {
		result.Builds = "IN PROGRESS"
	}
	if e := a.save(result); e != nil {
		return e
	}
	if built < len(specs) {
		if e := a.build(work, specs[built:], measure); e != nil {
			if e == errCapacityExhausted || e == errCapacityPause {
				stop, controlErr := budget.pauseRequested(false)
				if controlErr != nil {
					return controlErr
				}
				if a.pauseCapacity || stop {
					result.Builds = "PAUSED"
					return pause(saveCapacity, e)
				}
			}
			if e == errBatchDrained {
				if stop, controlErr := budget.pauseRequested(false); stop && controlErr == nil {
					result.Builds = "PAUSED"
					if result.Savepoint != nil && result.Savepoint.Reason == saveStage {
						return pause(saveStage, nil)
					}
					return pause(pauseOperator, nil)
				}
			}
			if errors.Is(e, errActiveExpired) {
				return holdActive(e)
			}
			result.Builds = "BLOCKED"
			if len(result.Phases) > 0 && result.Phases[len(result.Phases)-1].Status == "FAIL" {
				result.Builds = "FAIL"
			}
			if errors.Is(e, errReadExpired) {
				return hold(e)
			}
			if ssoPause && errors.Is(e, errBuildSSO) {
				return pause(pauseBuildSSO, e)
			}
			if a.checkpoint != nil && pauseOnAudit(a.retain) && errors.Is(e, errBuildAudit) {
				return pause("audit failed", e)
			}
			return e
		}
	}
	result.Builds = "PASS"
	if a.retain == "after-builds" && a.checkpoint != nil && built < len(specs) {
		return pause("builds complete", nil)
	}
	for i := served; i < len(specs); i++ {
		s := specs[i]
		if e := gate(); e != nil {
			return errors.Join(err, e)
		}
		continuing := result.Savepoint != nil && (result.Savepoint.Active != nil || result.Savepoint.Reason == saveRemoval)
		if stop, controlErr := budget.pauseRequested(false); controlErr != nil {
			return errors.Join(err, controlErr)
		} else if stop && err == nil && !continuing {
			return pause(pauseOperator, nil)
		}
		if ssoPause && !continuing {
			if e := a.beforeService(work); e != nil {
				if errors.Is(e, errReadExpired) && err == nil {
					return hold(e)
				}
				if errors.Is(e, errCampaignSSO) && err == nil {
					return pause(pauseBeforeRowSSO, e)
				}
				return errors.Join(err, e)
			}
			if e := gate(); e != nil {
				return errors.Join(err, e)
			}
		}
		if stop, controlErr := budget.pauseRequested(i == len(specs)-1); controlErr != nil {
			return errors.Join(err, controlErr)
		} else if stop && !continuing {
			if err != nil {
				return errors.Join(err, fmt.Errorf("cannot pause with failed rows"))
			}
			return pause(pauseOperator, nil)
		}
		if !continuing {
			result.Savepoint = nil
		}
		result.Rows[i].Status = "IN PROGRESS"
		if e := a.save(result); e != nil {
			return errors.Join(err, e)
		}
		start := time.Now()
		if a.owner != nil {
			a.owner.disableActive = err != nil
		}
		status, rowErr := a.row(work, s)
		result.Rows[i].ElapsedMS = time.Since(start).Milliseconds()
		if errors.Is(rowErr, errActiveExpired) && err == nil {
			return holdActive(rowErr)
		}
		result.Rows[i].Status = status
		if ssoPause && status == "BLOCKED" && rowErr == errResetSSO && err == nil {
			served = i + 1
			return pause(pauseResetSSO, rowErr)
		}
		if status == "PASS" && rowErr == nil && err == nil {
			served = i + 1
			if e := snapshot(saveReset); e != nil {
				return e
			}
		}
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
	if len(steps) > 1 && runErr == errResetSSO && steps[len(steps)-1].Name == "row cleanup and shared project verification" && steps[len(steps)-1].Status == "BLOCKED" {
		for _, step := range steps[:len(steps)-1] {
			if step.Status != "PASS" {
				return "BLOCKED", fmt.Errorf("cannot retain after a failed service check")
			}
		}
		return "BLOCKED", errResetSSO
	}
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
