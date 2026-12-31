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
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"lvx-deploy/internal/defaults"
	"lvx-deploy/internal/repository"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

// TestWorkloadCampaignAWS owns one explicitly acknowledged, fresh or paused
// project. Never invoke the isolated scenario as a subtest: it owns teardown.
func TestWorkloadCampaignAWS(t *testing.T) {
	skipUnlessLiveAWS(t)
	requireLiveAWSScenario(t, envRunCampaign)
	reportWorkloadPaths(t, "campaign.json")
	specs, budget, err := loadSharedRows(os.Getenv)
	if err != nil {
		t.Fatal(err)
	}
	if err := budget.check(time.Now()); err != nil {
		t.Fatal(err)
	}
	dir := strings.TrimSpace(os.Getenv(EnvE2EAWSWorkloadEvidence))
	root, err := livePreflightSourceRoot()
	if err != nil {
		t.Fatal(err)
	}
	adapter := root
	frozen := os.Getenv("LVX_QUALIFICATION_FROZEN") == "1"
	if frozen {
		if filepath.Base(adapter) != "runner" || filepath.Dir(adapter) != filepath.Dir(dir) {
			t.Fatal("unexpected runner location")
		}
		root = filepath.Join(filepath.Dir(adapter), "candidate")
	}
	action, retain := os.Getenv(envCampaignAction), os.Getenv(envCampaignRetain)
	if err := campaignControls(action, retain); err != nil {
		t.Fatal(err)
	}
	capacitySetting := os.Getenv(envPauseCapacity)
	if capacitySetting != "" && (capacitySetting != "1" || action == "cleanup") {
		t.Fatal("capacity pause requires separate idle retention approval, unset for cleanup")
	}
	holdSetting := os.Getenv(envHoldActive)
	if holdSetting != "" && (holdSetting != "1" || !pauseOnSSO(retain) || action == "cleanup") {
		t.Fatal("active retention requires separate approval and SSO retention")
	}
	deferSetting := os.Getenv(envDeferVerification)
	if deferSetting != "" && (deferSetting != "1" || !pauseOnSSO(retain) || action == "cleanup") {
		t.Fatal("deferred verification requires explicit SSO retention and an active campaign")
	}
	var project liveAWSProject
	if action == "cleanup" {
		project, err = campaignProjectForCleanup(os.Getenv(EnvE2EAWSProjectDir), os.Getenv(EnvE2EAWSExpectedProjectID))
		if err != nil {
			t.Fatal(err)
		}
	} else {
		project = requireAWSProject(t)
	}
	if err := validateLiveWorkspace(root, project.Dir, project.ProjectID, project.Name); err != nil {
		t.Fatal(err)
	}
	lock, err := lockCampaignProject(project.Dir)
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Close()
	if err := validateCampaignDirectory(root, dir, action == ""); err != nil {
		t.Fatal(err)
	}
	runner := execLiveProcessRunner{}
	commit, err := runner.Run(t.Context(), "git", "-C", root, "rev-parse", "HEAD")
	if err != nil || strings.TrimSpace(string(commit)) != os.Getenv(envCampaignCommit) {
		t.Fatal("campaign source differs from approved commit")
	}
	if err := checkQualificationWorkspace(root, project.Dir, dir, strings.TrimSpace(string(commit)), "campaign", specs); err != nil {
		t.Fatal(err)
	}
	if err := checkLiveSourceClean(t.Context(), runner, root); err != nil {
		t.Fatal(err)
	}
	var cli, cliHash, sidecar string
	var identity frozenIdentity
	if frozen {
		identity, err = checkFrozenRunner(t, adapter, strings.TrimSpace(string(commit)), specs[0].ManifestSHA256)
		cli = filepath.Join(filepath.Dir(adapter), "lvx")
		cliHash, sidecar = identity.Binaries["lvx"], identity.Binaries["lvx-auth-linux-amd64"]
	} else {
		if _, err := runner.Run(t.Context(), "git", "-C", root, "ls-files", "--error-unmatch", "--", filepath.Join("test", "e2e", specs[0].ManifestPath)); err != nil {
			t.Fatal("campaign manifest must be tracked")
		}
		cli, cliHash, sidecar, err = buildWorkloadCandidate(root, t.TempDir())
	}
	if err != nil {
		t.Fatal(err)
	}
	repo := repository.NewWithPaths(filepath.Join(project.Dir, defaults.PlanFileName), filepath.Join(project.Dir, defaults.StateFileName))
	h := &TestHelper{t: t, tempDir: project.Dir, binPath: cli}
	c := sharedWorkloadProject{
		cleanupOnly: action == "cleanup", specs: specs, campaignDir: dir, holdActive: holdSetting == "1", workloadRun: workloadRun{h: h, repo: repo, project: project, root: root, runner: runner, commit: commit, cliHash: cliHash, sidecarHash: sidecar},
		scope: liveInventoryScope{ProjectID: project.ProjectID, Region: project.Region, Profile: project.Profile},
		dir:   dir, budget: budget, models: make(map[string]string), configs: make(map[string]liveScenarioPreflightConfig),
	}
	c.concurrency, c.pipeline, err = campaignSchedule(os.Getenv, len(specs))
	c.inheritSchedule = action != "" && os.Getenv(envPipeline) == "" && retain != "after-builds"
	if err != nil {
		t.Fatal(err)
	}
	c.ready = make(map[string]campaignImage)
	p, s, err := c.read()
	if err != nil {
		t.Fatal(err)
	}
	if action == "" {
		if err := validateCampaignStart(p, s); err != nil {
			t.Fatal(err)
		}
	}
	for _, spec := range specs {
		cfg, err := loadLiveScenarioPreflightConfig(root, func(key string) string {
			if key == EnvE2EAWSPreflightInstanceType {
				return spec.Row.InstanceType
			}
			return os.Getenv(key)
		})
		if err != nil {
			t.Fatal(err)
		}
		if action != "cleanup" && (!cfg.RequireDockerHubToken || !cfg.DockerHubTokenPresent || (spec.Row.Gated && (!p.Credentials.HuggingFace.Configured() || !cfg.HuggingFaceTokenPresent))) {
			t.Fatal("campaign credential requirements not met")
		}
		if cfg.ExpectedAccountID != project.AccountID || cfg.ExpectedProfile != project.Profile || cfg.ExpectedRegion != project.Region || cfg.ExpectedProjectName != project.Name {
			t.Fatal("campaign identity does not match the approved disposable project")
		}
		c.ceiling = max(c.ceiling, spec.MaxGVTvCPUs)
		cfg.MaxGPUInstances = 1 // initial service, then explicit overlap check
		cfg.MaxGVTvCPUs = spec.MaxGVTvCPUs
		c.configs[spec.Row.ID] = cfg
	}
	c.base = c.configs[specs[0].Row.ID]
	c.base.MaxGPUInstances, c.base.MaxGVTvCPUs = 0, 0
	// Verify ownership before arming cleanup. A rejected continuation must
	// leave the paused checkpoint intact, including when credentials expired.
	handoff, stopHandoff := budget.workContext(t.Context())
	defer stopHandoff()
	handoff, cancel := context.WithTimeout(handoff, 30*time.Minute)
	defer cancel()
	var previous *campaignResult
	if action != "" {
		prior, err := c.readPause(dir, specs, action)
		if err == nil && (prior.RunnerCommit != identity.Runner || prior.RunnerHash != identity.Binaries["workload.test"]) {
			t.Fatal("continuation runner changed")
		}
		if err != nil {
			t.Fatal(err)
		}
		t.Setenv(EnvE2EAWSWorkloadEvidence, c.dir)
		t.Logf("Continuation evidence %s", c.dir)
		if terminalShell(s) && (action != "cleanup" || prior.Pause.Reason != saveCleanup || prior.Pause.Change == nil) {
			t.Fatal("deleted bootstrap permits final inventory only")
		}
		if prior.Pause.Change != nil {
			if err := c.restoreChange(handoff, p, s, prior.Pause, action == "cleanup"); err != nil {
				t.Fatalf("Transition recovery refused. Check live costs and inventory. %v", err)
			}
		} else if prior.Pause.Active != nil {
			if err := c.restoreActive(handoff, p, s, specs, prior.Pause, action == "cleanup"); err != nil {
				t.Fatalf("Active continuation refused. Check project exposure and ongoing charges. %v", err)
			}
		} else if prior.Pause.Reason == saveCapacity {
			if err := c.restoreCapacity(p, s, prior.Pause); err != nil {
				t.Fatal(err)
			}
		} else if err := c.restoreImages(p, s, specs, *prior.Pause); err != nil {
			t.Fatal(err)
		}
		if prior.Pause.Change == nil && prior.Pause.Active == nil && (action == "resume" || action == "recover") {
			started := time.Now()
			verify := c.verifyResume
			if prior.Pause.Reason == saveCapacity {
				verify = c.verifyCapacity
			}
			if err := verify(handoff, prior.Pause); err != nil {
				t.Fatalf("Continuation refused. Project remains billable. Verify inventory and recovery status. %v", err)
			}
			if action == "recover" {
				if e := captureWorkloadEvidence(handoff, c.runner, c.scope, c.project.Dir, c.dir, 1, "recovered campaign verification", "", prior.Pause.Budget.Started, nil, nil); e != nil {
					t.Fatalf("Missing recovery evidence. Project remains billable. %v", e)
				}
			}
			label := "retained project verification"
			if prior.Pause.Reason == pauseResetSSO {
				label = "retained images and interrupted reset verification"
			}
			prior.Phases = append(prior.Phases, campaignPhase{Name: label, Status: "PASS", ElapsedMS: time.Since(started).Milliseconds()})
		}
		previous = &prior
	}
	if action == "cleanup" && previous.Pause.Reason == saveCapacity {
		if err := c.capacityPreflight(handoff); err != nil {
			t.Fatal(err)
		}
	}
	if action == "" || (action == "cleanup" && previous.Pause.Active == nil && previous.Pause.Change == nil && previous.Pause.Reason != saveCapacity) {
		if err := c.preflight(handoff, c.base); err != nil {
			t.Fatal(err)
		}
	}
	if previous != nil && previous.Pause.Change != nil {
		nowP, nowS, readErr := c.read()
		if readErr != nil || activeDigest([]any{nowP, nowS}) != activeDigest([]any{p, s}) {
			t.Fatal("transition files changed during handoff")
		}
	} else if previous != nil {
		binding, err := c.boundFiles(dir, previous.Pause.Active)
		if err != nil || binding != previous.Pause.Binding {
			t.Fatal("paused project changed during preflight")
		}
	}
	if err := budget.check(time.Now()); err != nil {
		t.Fatal(err)
	}
	t.Logf("campaign source=%s CLI sha256=%s sidecar sha256=%s manifest=%s", strings.TrimSpace(string(commit)), cliHash, sidecar, specs[0].ManifestSHA256)
	events := campaignEvents{}
	actions := campaignActions{admit: c.admitBatch, pipeline: c.pipeline, owner: &c, pauseCapacity: capacitySetting == "1",
		snapshot: func(reason string) (*campaignPause, error) {
			cp, err := c.localSavepoint(dir, reason)
			if err != nil {
				return nil, err
			}
			return cp, recoveryEvent(c.dir, reason, "RECORDED")
		},
		deferVerification: deferSetting == "1",
		previous:          previous, cleanupOnly: action == "cleanup", retain: retain,
		setup: c.setup, build: c.build, row: c.row, teardown: c.teardown, save: func(r campaignResult) error {
			r.RunnerCommit, r.RunnerHash = identity.Runner, identity.Binaries["workload.test"]
			r.BuildConcurrency, r.CLIHash, r.SidecarHash = c.concurrency, cliHash, sidecar
			if err := r.save(dir); err != nil {
				return err
			}
			if events != nil && events.record(c.dir, r) != nil {
				t.Log("Cannot record campaign transitions. Check campaign.json for status.")
				events = nil
			}
			return nil
		},
	}
	if pauseOnSSO(retain) {
		actions.beforeService = func(ctx context.Context) error {
			if err := c.checkReadAccess(ctx); err != nil {
				return err
			}
			return c.preflight(ctx, c.base)
		}
	}
	// Manual retention has its own explicit approval, independent of automatic policies.
	actions.checkpoint = func(ctx context.Context, reason string) (*campaignPause, error) {
		if reason == saveCapacity {
			return c.capacityCheckpoint(ctx)
		}
		return c.checkpoint(ctx, dir, reason)
	}
	t.Logf("Campaign scheduling: up to %d image workers, automatic scheduling %t, one service at a time", c.concurrency, c.pipeline)
	work := t.Context()
	if !actions.cleanupOnly {
		work = startWorkWindow(t, c.dir, &budget, specs[0].CleanupTimeout, true, project)
		c.budget = budget
	}
	err = executeCampaign(work, strings.TrimSpace(string(commit)), specs, budget, actions)
	if errors.Is(err, errReadExpired) || errors.Is(err, errCampaignSSO) || errors.Is(err, errActiveExpired) {
		budget.observeAccess(err)
	}
	if err != nil {
		t.Fatal(err)
	}
}

type sharedWorkloadProject struct {
	pipeline        bool
	inheritSchedule bool
	next            *workloadMatrixSpec
	served          int
	reportBuild     func(string, time.Time) error
	capacity        *capacityBatch
	change          *campaignPause
	specs           []workloadMatrixSpec
	cleanupOnly     bool
	disableActive   bool
	campaignDir     string
	holdActive      bool
	active          *campaignActive
	publish         func(*campaignPause) error
	workloadRun
	concurrency, ceiling           int
	ready                          map[string]campaignImage
	scope                          liveInventoryScope
	budget                         workloadBudget
	dir                            string
	base                           liveScenarioPreflightConfig
	configs                        map[string]liveScenarioPreflightConfig
	baseline                       campaignBaseline
	models                         map[string]string
	generator                      *workloadGenerator
	rowStarted                     time.Time
	cacheRepository, runtimeDigest string
}

func (c *sharedWorkloadProject) read() (plan.Project, state.Project, error) {
	p, err := c.repo.ReadPlan()
	if err != nil {
		return p, state.Project{}, fmt.Errorf("read campaign plan")
	}
	s, err := c.repo.ReadState()
	if err != nil || p.ID != c.project.ProjectID || s.ID != p.ID || p.Name != c.project.Name || s.Name != p.Name || s.Provider.AWS == nil || s.Provider.AWS.AccountID != c.project.AccountID || s.Provider.AWS.Region != c.project.Region || (p.OnDeploy != "" && !(c.cleanupOnly && p.OnDeploy == common.ActionDelete)) {
		return p, s, fmt.Errorf("campaign project identity or intent changed")
	}
	return p, s, nil
}

func validateCampaignStart(p plan.Project, s state.Project) error {
	if p.OnDeploy != "" || p.Network.Edge.Enabled || p.Network.Edge.OnDeploy != "" || p.Network.Edge.WAF.Enabled || (p.Network.Foundation.OnDeploy != "" && p.Network.Foundation.OnDeploy != common.ActionCreate) ||
		s.Network.Deployed() || s.Network.AWS != nil || s.ActiveDeployment != nil || strings.TrimSpace(p.Credentials.DockerHub.Username) == "" ||
		len(p.Models)+len(s.Models) != 0 || !emptyWorkloads(p, s) || s.Provider.AWS == nil || s.Provider.AWS.Storage.BucketName != "" || s.Provider.AWS.TempEC2Workers.HasActiveStagingWorkers() {
		return fmt.Errorf("campaign requires a fresh bootstrapped project with credentials only")
	}
	return nil
}

func emptyWorkloads(p plan.Project, s state.Project) bool {
	return len(p.Services)+len(p.Images)+len(p.Endpoints)+len(p.Keys)+len(s.Services)+len(s.Images)+len(s.Endpoints)+len(s.Keys) == 0
}

func (c *sharedWorkloadProject) preflight(ctx context.Context, cfg liveScenarioPreflightConfig) error {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Minute)
	defer cancel()
	commit, err := c.runner.Run(ctx, "git", "-C", c.root, "rev-parse", "HEAD")
	if err != nil || strings.TrimSpace(string(commit)) != strings.TrimSpace(string(c.commit)) {
		return fmt.Errorf("frozen source changed during campaign")
	}
	run := liveCandidatePreflightRunner(c.h)
	var expired bool
	var retryBaseline func(plan.Project, state.Project) (state.Project, error)
	if c.capacity != nil && cfg.BuildTypes != nil {
		retryBaseline = func(p plan.Project, s state.Project) (state.Project, error) {
			_, baseline, err := capacityBaseline(p, s, c.capacity.images)
			return baseline, err
		}
	}
	_, err = runLiveScenarioPreflight(ctx, cfg, liveScenarioPreflightDeps{Process: c.runner, CapacityRetryBaseline: retryBaseline, RunCandidate: func(ctx context.Context) *CmdResult {
		r := run(ctx)
		expired = campaignSSOFailure(r)
		return r
	}})
	if err != nil && expired && ctx.Err() == nil {
		err = errCampaignSSO
	}
	if err == nil || expired {
		c.budget.observeAccess(err)
	}
	return err
}

func (c *sharedWorkloadProject) setup(ctx context.Context) error {
	if err := requireAppliedGVTQuota(ctx, c.runner, c.scope, c.ceiling); err != nil {
		return err
	}
	p, s, err := c.read()
	if err != nil {
		return err
	}
	// A recovered setup can still be creating subnets. Check the planned
	// zones until the network settles, then verify actual subnets before work.
	var network *state.NetworkAWS
	if s.Network.Status == state.NetworkStatusReady {
		network = s.Network.AWS
	}
	if err := checkQualificationZones(ctx, c.runner, c.scope.Profile, c.scope.Region, p.Network.Foundation.ZoneCount, network, qualificationTypes(c.specs, c.concurrency)); err != nil {
		return err
	}
	if !p.Network.Edge.Enabled {
		if err := validateCampaignStart(p, s); err != nil {
			return err
		}
		cp, e := c.newChange(saveSetup, "network edit")
		if e != nil {
			return e
		}
		if err := c.recordChange(cp, "network edit"); err != nil {
			return err
		}
		if c.h.RunLiveContext(ctx, "network", "edge", "add", "--nat-mode", "single").ExitCode != 0 {
			return fmt.Errorf("plan shared network")
		}
	}
	cp, err := c.newChange(saveSetup, "network planned")
	if err != nil {
		return err
	}
	if err := c.recordChange(cp, "network planned"); err != nil {
		return err
	}
	if err := c.preflight(ctx, c.base); err != nil {
		if c.holdActive && errors.Is(err, errCampaignSSO) {
			return errActiveExpired
		}
		return err
	}
	if _, settled := c.idleBaseline(p, s); settled != nil {
		if err := c.recordChange(cp, "network submitted"); err != nil {
			return err
		}
		result := c.h.RunLiveContextAttached(ctx, "deploy", "--yes", "--wait-services")
		if result.ExitCode != 0 {
			if c.holdActive && campaignSSOFailure(result) {
				return errActiveExpired
			}
			return fmt.Errorf("provision shared network")
		}
	}
	if err := c.recordChange(cp, "network settled"); err != nil {
		return err
	}
	err = c.verifyBaseline(ctx)
	if c.holdActive && (errors.Is(err, errReadExpired) || errors.Is(err, errCampaignSSO)) {
		return errActiveExpired
	}
	return err
}

func campaignImageArgs(spec workloadMatrixSpec) []string {
	row := spec.Row
	args := []string{"image", "add", row.Model + ":" + row.Revision, "--name", "qual-" + row.ID, "--instance-type", row.InstanceType, "--runtime", "vllm@" + spec.Campaign.RuntimeVersion, "--runtime-arg", fmt.Sprintf("max-model-len=%d", row.MaxModelLen), "--yes"}
	if row.MaxNumSeqs != 0 {
		args = append(args, "--runtime-arg", fmt.Sprintf("max-num-seqs=%d", row.MaxNumSeqs))
	}
	return args
}

func (c *sharedWorkloadProject) row(ctx context.Context, spec workloadMatrixSpec) (string, error) {
	dir := filepath.Join(c.dir, spec.Row.ID)
	if err := os.Mkdir(dir, 0700); err != nil {
		return "BLOCKED", err
	}
	c.h.t.Setenv(EnvE2EAWSWorkloadEvidence, dir)
	if c.change != nil && c.change.Reason == saveRemoval {
		if err := c.finishRemoval(ctx, spec, dir); err != nil {
			if c.holdActive && (errors.Is(err, errReadExpired) || errors.Is(err, errActiveExpired)) {
				return "IN PROGRESS", errActiveExpired
			}
			return "BLOCKED", err
		}
		c.change = nil
		return "PASS", nil
	}
	c.rowStarted = time.Now().UTC()
	if c.active != nil {
		c.rowStarted = c.active.Started
	}
	cfg := c.configs[spec.Row.ID]
	if c.active != nil && c.active.Prefetch != nil {
		if err := c.finishPrefetch(ctx, spec); err != nil {
			if errors.Is(err, errActiveExpired) {
				return "IN PROGRESS", err
			}
			return "BLOCKED", err
		}
	}
	p, st, err := c.read()
	if err != nil || c.verifyImages(p, st) != nil {
		return "BLOCKED", fmt.Errorf("campaign images changed before serving")
	}
	var image plan.Image
	for _, img := range p.Images {
		if c.ready[img.ID].row == spec.Row.ID {
			image = img
		}
	}
	if image.ID == "" {
		return "BLOCKED", fmt.Errorf("no approved image for service")
	}
	results, err := c.executeRow(ctx, spec, c.budget, cfg, dir, image, false, c)
	if errors.Is(err, errActiveExpired) {
		return "IN PROGRESS", err
	}
	return campaignRowOutcome(results, err)
}

func (c *sharedWorkloadProject) teardown(ctx context.Context) error {
	owned, err := campaignProjectForCleanup(c.project.Dir, c.project.ProjectID)
	if err != nil || owned != c.project {
		return fmt.Errorf("teardown identity changed, verify the approved project before recovery")
	}
	if err := c.checkReadAccess(ctx); err != nil {
		return err
	}
	teardown := c.finishTeardown(ctx)
	inventory := c.verifyFinalInventory(ctx)
	return errors.Join(teardown, inventory, recordDisposition(c.dir, "runner inventory", inventory))
}

func recordDisposition(dir, phase string, err error) error {
	if dir == "" {
		return nil
	}
	status := "PASS"
	if err != nil {
		status = "FAIL"
	}
	return recoveryEvent(dir, phase, status)
}

func (c *sharedWorkloadProject) workerLimit() int    { return c.concurrency }
func (c *sharedWorkloadProject) canHoldActive() bool { return c.holdActive }
func (c *sharedWorkloadProject) networkReady()       { c.change = nil }
func (c *sharedWorkloadProject) bindCheckpoint(publish func(*campaignPause) error) {
	c.publish = publish
}
func (c *sharedWorkloadProject) bindBackground(report func(string, time.Time) error) {
	c.reportBuild = report
}
func (c *sharedWorkloadProject) selectRow(row int, next *workloadMatrixSpec, failed bool) {
	c.served, c.next, c.disableActive = row, next, failed
}

func (c *sharedWorkloadProject) startCleanup() error {
	if c.repo == nil {
		return nil
	}
	cp := c.change
	if cp == nil || cp.Reason != saveCleanup {
		var err error
		cp, err = c.newChange(saveCleanup, "cleanup requested")
		if err != nil {
			c.change = nil
			return err
		}
	}
	return c.recordChange(cp, cp.Change.Phase)
}

func (c *sharedWorkloadProject) checkHold(cp *campaignPause) error {
	if cp.Change != nil {
		p, s, e := c.read()
		if e != nil || cp.Binding != activeDigest(cp.Change) || c.checkChange(cp, p, s) != nil {
			return fmt.Errorf("row deletion scope changed")
		}
	} else {
		binding, e := c.boundFiles(c.campaignDir, cp.Active)
		if e != nil || binding != cp.Binding {
			return fmt.Errorf("active checkpoint changed")
		}
	}
	return nil
}
