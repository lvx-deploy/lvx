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
	"lvx-deploy/internal/deploy/providers/aws/pullthrough"
	"lvx-deploy/internal/repository"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

// TestWorkloadCampaignAWS owns one explicitly acknowledged, newly bootstrapped
// project. Never invoke the isolated scenario as a subtest: it owns teardown.
func TestWorkloadCampaignAWS(t *testing.T) {
	skipUnlessLiveAWS(t)
	requireLiveAWSScenario(t, envRunCampaign)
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
	if err := validateCampaignEvidence(root, dir); err != nil {
		t.Fatal(err)
	}
	project := requireAWSProject(t)
	if err := validateLiveWorkspace(root, project.Dir, project.ProjectID, project.Name); err != nil {
		t.Fatal(err)
	}
	runner := execLiveProcessRunner{}
	commit, err := runner.Run(t.Context(), "git", "-C", root, "rev-parse", "HEAD")
	if err != nil || strings.TrimSpace(string(commit)) != os.Getenv(envCampaignCommit) {
		t.Fatal("campaign source differs from approved commit")
	}
	if err := checkLiveSourceClean(t.Context(), runner, root); err != nil {
		t.Fatal(err)
	}
	if _, err := runner.Run(t.Context(), "git", "-C", root, "ls-files", "--error-unmatch", "--", filepath.Join("test", "e2e", specs[0].ManifestPath)); err != nil {
		t.Fatal("campaign manifest must be tracked")
	}
	cli, cliHash, sidecar, err := buildWorkloadCandidate(root, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	repo := repository.NewWithPaths(filepath.Join(project.Dir, defaults.PlanFileName), filepath.Join(project.Dir, defaults.StateFileName))
	h := &TestHelper{t: t, tempDir: project.Dir, binPath: cli}
	c := sharedWorkloadProject{
		workloadRun: workloadRun{h: h, repo: repo, project: project, root: root, runner: runner, commit: commit, cliHash: cliHash, sidecarHash: sidecar},
		scope:       liveInventoryScope{ProjectID: project.ProjectID, Region: project.Region, Profile: project.Profile},
		dir:         dir, budget: budget, models: make(map[string]string), configs: make(map[string]liveScenarioPreflightConfig),
	}
	p, s, err := c.read()
	if err != nil {
		t.Fatal(err)
	}
	if err := validateCampaignStart(p, s); err != nil {
		t.Fatal(err)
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
		if !cfg.RequireDockerHubToken || !cfg.DockerHubTokenPresent || (spec.Row.Gated && (!p.Credentials.HuggingFace.Configured() || !cfg.HuggingFaceTokenPresent)) {
			t.Fatal("campaign credential requirements not met")
		}
		if cfg.ExpectedAccountID != project.AccountID || cfg.ExpectedProfile != project.Profile || cfg.ExpectedRegion != project.Region || cfg.ExpectedProjectName != project.Name {
			t.Fatal("campaign identity does not match the approved disposable project")
		}
		cfg.MaxGPUInstances = 1 // first build and service, then explicit overlap check
		cfg.MaxGVTvCPUs = spec.MaxGVTvCPUs
		c.configs[spec.Row.ID] = cfg
	}
	c.base = c.configs[specs[0].Row.ID]
	c.base.MaxGPUInstances, c.base.MaxGVTvCPUs = 0, 0
	// Do not arm a destructive cleanup until the actual account, candidate and
	// empty project have been checked. Operator retains bootstrap on refusal.
	if err := c.preflight(t.Context(), c.base); err != nil {
		t.Fatal(err)
	}
	t.Logf("campaign source=%s CLI sha256=%s sidecar sha256=%s manifest=%s", strings.TrimSpace(string(commit)), cliHash, sidecar, specs[0].ManifestSHA256)
	err = executeCampaign(t.Context(), strings.TrimSpace(string(commit)), specs, budget, campaignActions{
		setup: c.setup, row: c.row, teardown: c.teardown, save: func(r campaignResult) error { return r.save(dir) },
	})
	if err != nil {
		t.Fatal(err)
	}
}

type sharedWorkloadProject struct {
	workloadRun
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
	if err != nil || p.ID != c.project.ProjectID || s.ID != p.ID || p.Name != c.project.Name || s.Name != p.Name || s.Provider.AWS == nil || s.Provider.AWS.AccountID != c.project.AccountID || s.Provider.AWS.Region != c.project.Region || p.OnDeploy != "" {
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
	_, err = runLiveScenarioPreflight(ctx, cfg, liveScenarioPreflightDeps{Process: c.runner, RunCandidate: liveCandidatePreflightRunner(c.h)})
	return err
}

func (c *sharedWorkloadProject) setup(ctx context.Context) error {
	// Network edge add also plans the foundation. Project storage, credentials
	// and runtime caches are managed by deploy as their consumers appear.
	if c.h.RunLiveContext(ctx, "network", "edge", "add", "--nat-mode", "single").ExitCode != 0 {
		return fmt.Errorf("plan shared network")
	}
	if err := c.preflight(ctx, c.base); err != nil {
		return err
	}
	if c.h.RunLiveContextAttached(ctx, "deploy", "--yes", "--wait-services").ExitCode != 0 {
		return fmt.Errorf("provision shared network")
	}
	return c.verifyBaseline(ctx)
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
	c.rowStarted = time.Now().UTC()
	cfg := c.configs[spec.Row.ID]
	p, _, err := c.read()
	if err != nil {
		return "BLOCKED", err
	}
	if err := checkWorkloadZoneOfferings(ctx, c.runner, c.scope.Profile, c.scope.Region, spec.Row.InstanceType, p.Network.Foundation.ZoneCount); err != nil {
		return "BLOCKED", err
	}
	if c.h.RunLiveContext(ctx, campaignImageArgs(spec)...).ExitCode != 0 {
		return "BLOCKED", fmt.Errorf("resolve pinned campaign image")
	}
	p, s, err := c.read()
	if err != nil || len(p.Images) != 1 || len(s.Images) != 0 || len(p.Services)+len(p.Keys)+len(p.Endpoints) != 0 {
		return "BLOCKED", fmt.Errorf("unexpected plan after image selection")
	}
	image := p.Images[0]
	if err := validateWorkloadImage(spec, image); err != nil {
		return "BLOCKED", err
	}
	if err := c.preflight(ctx, cfg); err != nil {
		return "BLOCKED", err
	}
	pin := spec.Row.Model + ":" + spec.Revision
	if id, ok := c.models[pin]; ok && id != image.ModelID {
		return "BLOCKED", fmt.Errorf("matching weights were not reused")
	}
	c.models[pin] = image.ModelID
	c.cacheRepository = pullthrough.ECRRepositoryFromUpstream(c.project.ProjectID, image.Resolved.Runtime.UpstreamImageRef)
	c.runtimeDigest = spec.RuntimeDigest
	results, err := c.executeRow(ctx, spec, c.budget, cfg, dir, image, false, c)
	return campaignRowOutcome(results, err)
}

func (c *sharedWorkloadProject) teardown(ctx context.Context) error {
	owned, err := loadLiveAWSProject(c.project.Dir, c.project.ProjectID)
	if err != nil || owned != c.project {
		return fmt.Errorf("teardown identity changed, verify the approved project before recovery")
	}
	var generatorErr error
	if c.generator != nil {
		generatorErr = c.generator.cleanupAndRevoke(ctx)
	}
	// All settled row resources have already been checked by exact identity.
	// For partial failures use the project audit and scoped dry-run discovery.
	err = cleanupWorkloadProject(ctx, c.h, c.repo, c.runner, c.scope, c.project.AccountID, concurrentImageIdentity{}, concurrentServiceIdentity{})
	return errors.Join(generatorErr, err, c.verifyFinalInventory(ctx))
}
