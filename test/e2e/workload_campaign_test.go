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
	qual "lvx-deploy/qualification/runner"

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
	envPipeline         = "LVX_E2E_AWS_CAMPAIGN_PIPELINE"
	envBuildConcurrency = "LVX_E2E_AWS_BUILD_CONCURRENCY"
	envRunCampaign      = "LVX_E2E_AWS_RUN_WORKLOAD_CAMPAIGN"
	envCampaignRows     = "LVX_E2E_AWS_WORKLOAD_ROWS"
	envCampaignCommit   = "LVX_E2E_AWS_CAMPAIGN_COMMIT"
	envCampaignHash     = "LVX_E2E_AWS_CAMPAIGN_MANIFEST_SHA256"
)

// The approved GPU ceiling supplies the default worker limit. One worker
// explicitly requests serial work. A build-only pause needs all images first.
func campaignSchedule(getenv func(string) string, rows int) (workers int, pipeline bool, err error) {
	switch getenv(envBuildConcurrency) {
	case "", "2":
		workers = 2
	case "1":
		workers = 1
	default:
		return 0, false, fmt.Errorf("build concurrency must be 1 or 2")
	}
	mode := getenv(envPipeline)
	if mode != "" && mode != "0" && mode != "1" {
		return 0, false, fmt.Errorf("set %s to 0 for isolated measurements or leave it unset", envPipeline)
	}
	eligible := rows > 1 && getenv(envCampaignRetain) != "after-builds"
	if mode == "1" && (!eligible || workers != 2) {
		return 0, false, fmt.Errorf("overlap requires multiple rows, two GPU slots and service testing")
	}
	return workers, eligible && mode != "0", nil
}

// The largest approved overlap sets the project ceiling. Every concurrent
// batch must also fit that ceiling after accounting for regional usage.
func loadSharedRows(getenv func(string) string) ([]workloadMatrixSpec, workloadBudget, error) {
	var budget workloadBudget
	if strings.TrimSpace(getenv(EnvE2EAWSWorkloadManifest)) == "" || !workloadRevisionPattern.MatchString(getenv(envCampaignCommit)) ||
		getenv(EnvE2EAWSWorkloadRow) != "" || getenv(EnvE2EAWSWorkloadRevision) != "" || getenv(EnvE2EAWSRunWorkloadMatrix) != "" || getenv(EnvE2EAWSPreflightInstanceType) != "" {
		return nil, budget, fmt.Errorf("select a pinned campaign without isolated row controls")
	}
	names := strings.Split(getenv(envCampaignRows), ",")
	if _, _, err := campaignSchedule(getenv, len(names)); err != nil {
		return nil, budget, err
	}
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
			return nil, budget, fmt.Errorf("campaign requires representative workloads, the reviewed manifest hash and approved spending settings")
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

	Pipeline                 bool
	Builds                   string
	BuildConcurrency         int
	RunnerCommit, RunnerHash string
	CLIHash, SidecarHash     string
	Phases                   []campaignPhase
	SetupMS, TeardownMS      int64
	Commit, ManifestSHA256   string
	Setup, Teardown          string
	Rows                     []workloadResult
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

// An admission decision applies to one deployment only. Pass an exact
// prefix to the builder so verification can release the service queue.
func (a campaignActions) buildNext(ctx context.Context, rows []workloadMatrixSpec, measure measureBuildPhase, budget workloadBudget, cp *campaignPause) (int, error) {
	count := len(rows)
	if a.admit != nil {
		var err error
		count, err = a.admit(ctx, rows)
		if err != nil {
			return 0, err
		}
		if count < 1 || count > min(2, len(rows)) || (a.owner != nil && count > a.owner.concurrency) {
			return 0, fmt.Errorf("invalid approved batch size")
		}
	}
	// A request can arrive during the capacity read. Drain an already
	// launched watch and keep an unlaunched rejection on its retry path.
	if cp != nil && cp.Active == nil && cp.Change == nil && cp.Reason != saveCapacity {
		if stop, err := budget.pauseRequested(false); err != nil {
			return 0, err
		} else if stop {
			return 0, errBatchDrained
		}
	}
	if err := errors.Join(ctx.Err(), budget.check(time.Now())); err != nil {
		return 0, err
	}
	return count, a.build(ctx, rows[:count], measure)
}

// A shared failure or an uncertain reset stops the batch. An isolated
// assertion failure stays failed even if later workloads succeed.
type campaignActions struct {
	admit             func(context.Context, []workloadMatrixSpec) (int, error)
	pipeline          bool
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
	result := campaignResult{Pipeline: a.pipeline, Commit: commit, ManifestSHA256: specs[0].ManifestSHA256, Setup: "NOT RUN", Builds: "NOT RUN", Teardown: "NOT RUN"}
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
	if a.pipeline && (a.admit == nil || len(specs) < 2 || a.retain == "after-builds") {
		return fmt.Errorf("invalid pipeline configuration")
	}
	if a.previous != nil {
		if a.previous.Pipeline != a.pipeline {
			return fmt.Errorf("campaign scheduling changed")
		}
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
		if result.Builds == "IN PROGRESS" {
			result.Builds = "BLOCKED"
			for i := range result.Phases {
				if result.Phases[i].Status == "IN PROGRESS" {
					result.Phases[i].Status = "BLOCKED"
				}
			}
		}
		err = errors.Join(err, budget.sealWindow())
		// One independent reserve, even when the work context has expired.
		limit := specs[0].CleanupTimeout
		end := time.Now().Add(limit)
		if deadline := budget.current().WorkDeadline; !deadline.IsZero() && deadline.Add(limit).Before(end) {
			end = deadline.Add(limit)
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
			if err != nil && point != nil && point.Reason != saveCleanup {
				// An isolated failed assertion must remain visible and cannot
				// be promoted to a resumable prefix by later successful work.
				result.Savepoint = nil
				return a.save(result)
			}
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
		setupCtx, stopSetup := context.WithTimeout(work, 2*time.Hour)
		setupErr := a.setup(setupCtx)
		stopSetup()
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
		idle, stop := context.WithTimeout(work, 15*time.Minute)
		defer stop()
		cp, e := a.checkpoint(idle, reason)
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
		if a.snapshot == nil || err != nil {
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
		case reason == saveStage || reason == saveNetwork:
		case served > 0 && (prior.Built == 0 || result.Builds == "PASS" || prior.Reason == saveReset):
			reason = saveReset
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
	// Only the owner mutates the project. While the endpoint is stable the
	// next worker can run detached, with its receipt bound to the service.
	if a.owner != nil {
		a.owner.reportBuild = func(status string, started time.Time) error {
			if built >= len(specs) {
				return fmt.Errorf("no queued build")
			}
			id := specs[built].Row.ID
			if status == "IN PROGRESS" {
				// Invalidate the service-only checkpoint before planning the worker.
				result.Savepoint = nil
				result.Phases = append(result.Phases, campaignPhase{Name: phaseImages, Rows: []string{id}, Status: status})
			} else {
				if len(result.Phases) == 0 {
					return fmt.Errorf("missing pipelined phase")
				}
				phase := &result.Phases[len(result.Phases)-1]
				if phase.Name != phaseImages || phase.Status != "IN PROGRESS" || !slices.Equal(phase.Rows, []string{id}) {
					return fmt.Errorf("unexpected pipelined phase")
				}
				phase.Status = status
				phase.ElapsedMS = time.Since(started).Milliseconds()
				if status == "PASS" {
					built++
					result.Phases = append(result.Phases, campaignPhase{Name: phaseVerify, Rows: []string{id}, Status: "PASS"})
					if built == len(specs) {
						result.Builds = "PASS"
					}
					// The service receipt replaces the dual checkpoint atomically.
					return nil
				}
			}
			return a.save(result)
		}
	}
	for op, scheduleErr := range qual.Steps(len(specs), served, a.pipeline, func() int { return built }) {
		if scheduleErr != nil {
			return errors.Join(err, scheduleErr)
		}
		i := op.Row
		if a.owner != nil {
			a.owner.served = i
			a.owner.next = nil
		}
		// In automatic mode consume the ready queue before requesting
		// another cold batch. A detached build can refill it during a row.
		if op.Build {
			if e := gate(); e != nil {
				return errors.Join(err, e)
			}
			result.Builds = "IN PROGRESS"
			if e := a.save(result); e != nil {
				return e
			}
			count, e := a.buildNext(work, specs[built:], measure, budget, result.Savepoint)
			if e != nil {
				if e == errCapacityExhausted || e == errCapacityPause {
					stop, controlErr := budget.pauseRequested(false)
					if controlErr != nil {
						return controlErr
					}
					if err == nil && (a.pauseCapacity || stop) {
						result.Builds = "PAUSED"
						return pause(saveCapacity, e)
					}
				}
				if e == errBatchDrained {
					if stop, controlErr := budget.pauseRequested(false); stop && controlErr == nil {
						if result.Savepoint != nil {
							switch result.Savepoint.Reason {
							case saveNetwork, saveReset, saveStage:
								return pause(result.Savepoint.Reason, nil)
							}
						}
						result.Builds = "PAUSED"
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
			built += count
			if built == len(specs) {
				result.Builds = "PASS"
				if a.retain == "after-builds" && a.checkpoint != nil {
					return pause("builds complete", nil)
				}
			}
			continue
		}
		if built == len(specs) {
			result.Builds = "PASS"
		} else if a.pipeline {
			result.Builds = "IN PROGRESS"
			if a.owner != nil && a.owner.concurrency == 2 && err == nil {
				a.owner.next = &specs[built]
			}
		}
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
			before, stop := context.WithTimeout(work, 5*time.Minute)
			e := a.beforeService(before)
			stop()
			if e != nil {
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
