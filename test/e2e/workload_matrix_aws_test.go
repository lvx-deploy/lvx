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
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"lvx-deploy/internal/awsregion"
	"lvx-deploy/internal/defaults"
	"lvx-deploy/internal/ec2quota"
	"lvx-deploy/internal/repository"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

// TestWorkloadMatrixAWS executes one explicitly authorized campaign row.
func TestWorkloadMatrixAWS(t *testing.T) {
	skipUnlessLiveAWS(t)
	requireLiveAWSScenario(t, EnvE2EAWSRunWorkloadMatrix)
	runWorkloadScenario(t, false)
}

func runWorkloadScenario(t *testing.T, recovery bool) {
	t.Helper()
	reportWorkloadPaths(t, "results.json")
	if os.Getenv(envRunCampaign) != "" || os.Getenv(envCampaignRows) != "" || os.Getenv(envBuildConcurrency) != "" || os.Getenv(envPipeline) != "" || os.Getenv(envCampaignAction) != "" || os.Getenv(envCampaignRetain) != "" || os.Getenv(envDeferVerification) != "" {
		t.Fatal("isolated workloads cannot run with campaign controls")
	}
	spec, budget, err := loadWorkloadRunConfig(os.Getenv)
	if err != nil {
		t.Fatal(err)
	}
	if recovery {
		if err := validateRecoveryScope(spec, budget); err != nil {
			t.Fatal(err)
		}
	}
	publicWorkload := !recovery && spec.Row.Purpose == "representative-workload"

	if publicWorkload && (spec.MaxGPUInstances != spec.Row.MaxGPUInstances || spec.MaxGVTvCPUs != spec.Row.MaxGVTvCPUs) {
		t.Fatal("workload bounds do not match the reviewed campaign row")
	}
	if err := budget.check(time.Now()); err != nil {
		t.Fatal(err)
	}
	evidenceDir := strings.TrimSpace(os.Getenv(EnvE2EAWSWorkloadEvidence))
	if err := validateWorkloadEvidenceDirectory(evidenceDir); err != nil {
		t.Fatal(err)
	}
	project := requireAWSProject(t)
	repo := repository.NewWithPaths(filepath.Join(project.Dir, defaults.PlanFileName), filepath.Join(project.Dir, defaults.StateFileName))
	planned, err := repo.ReadPlan()
	if err != nil {
		t.Fatal("read approved workload plan")
	}
	deployed, err := repo.ReadState()
	if err != nil {
		t.Fatal("read approved workload state")
	}
	image, err := validateRegressionStart(spec, planned, deployed)
	if err != nil {
		t.Fatal(err)
	}
	root, err := livePreflightSourceRoot()
	if err != nil {
		t.Fatal("resolve candidate checkout")
	}
	runner := execLiveProcessRunner{}
	if err := checkLiveSourceClean(context.Background(), runner, root); err != nil {
		t.Fatal(err)
	}
	commit, err := runner.Run(context.Background(), "git", "-C", root, "rev-parse", "HEAD")
	if err != nil || !workloadRevisionPattern.MatchString(strings.TrimSpace(string(commit))) {
		t.Fatal("resolve frozen candidate commit")
	}
	if err := checkQualificationWorkspace(root, project.Dir, evidenceDir, strings.TrimSpace(string(commit)), "isolated", []workloadMatrixSpec{spec}); err != nil {
		t.Fatal(err)
	}
	manifestTracked := filepath.Join("test", "e2e", spec.ManifestPath)
	if _, err := runner.Run(context.Background(), "git", "-C", root, "ls-files", "--error-unmatch", "--", manifestTracked); err != nil {
		t.Fatal("campaign manifest must be tracked in the frozen candidate")
	}
	cliPath, cliHash, sidecarHash, err := buildWorkloadCandidate(root, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	supervised := recovery && os.Getenv("LVX_E2E_AWS_RECOVERY_SUPERVISED") == "1"
	if supervised && (cliHash != os.Getenv("LVX_E2E_AWS_RECOVERY_CLI_SHA256") ||
		sidecarHash != os.Getenv("LVX_E2E_AWS_RECOVERY_SIDECAR_SHA256")) {
		t.Fatal("recovery build differs from reviewed candidate")
	}
	if recovery {
		isolateRecoveryCatalog(t)
	}
	h := &TestHelper{t: t, tempDir: project.Dir, binPath: cliPath}
	preflight, err := loadLiveScenarioPreflightConfig(root, os.Getenv)
	if err != nil {
		t.Fatal(err)
	}
	if preflight.InstanceType != spec.Row.InstanceType || preflight.MaxGVTvCPUs != spec.MaxGVTvCPUs || preflight.MaxGPUInstances != spec.MaxGPUInstances || !preflight.RequireDockerHubToken {
		t.Fatal("preflight settings do not match the approved row")
	}
	// The initial plan has one pending GPU; overlap is checked separately
	// against the two-instance bound immediately before scaling.
	if publicWorkload {
		preflight.MaxGPUInstances = 1
	}
	preflightCtx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	if err := checkQualificationZones(preflightCtx, runner, project.Profile, project.Region, planned.Network.Foundation.ZoneCount, deployed.Network.AWS, qualificationTypes([]workloadMatrixSpec{spec}, 1)); err != nil {
		cancel()
		t.Fatal(err)
	}
	_, err = runLiveScenarioPreflight(preflightCtx, preflight, liveScenarioPreflightDeps{Process: runner, RunCandidate: liveCandidatePreflightRunner(h)})
	cancel()
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("candidate commit=%s CLI sha256=%s sidecar sha256=%s row=%s model_revision=%s runtime_digest=%s", strings.TrimSpace(string(commit)), cliHash, sidecarHash, spec.Row.ID, spec.Revision, spec.RuntimeDigest)
	disarmFallback := func() {}
	// The supervised recovery run gives its remaining cleanup window to the
	// independent watchdog. Never add a second 90-minute allowance.
	if !supervised {
		disarmFallback = registerModelDiversityFailureCleanup(t, h, repo, project)
	}
	run := workloadRun{h: h, repo: repo, project: project, root: root, runner: runner, commit: commit, cliHash: cliHash, sidecarHash: sidecarHash}
	work := t.Context()
	if !recovery {
		work = startWorkWindow(t, evidenceDir, &budget, spec.CleanupTimeout, false, project)
	}
	results, runErr := run.executeRow(work, spec, budget, preflight, evidenceDir, image, recovery, nil)
	if len(results) > 0 && results[len(results)-1].Name == "cascade cleanup and absence" && results[len(results)-1].Status == "PASS" {
		disarmFallback()
	}
	if runErr != nil {
		t.Fatal(runErr)
	}
}

// Both live modes exercise the same pinned image, serving and measurement code.
// Only the campaign owns a project across multiple rows.
type workloadRun struct {
	h                    *TestHelper
	repo                 *repository.ProjectRepository
	project              liveAWSProject
	root                 string
	runner               liveProcessRunner
	commit               []byte
	cliHash, sidecarHash string
}

func (run workloadRun) executeRow(workCtx context.Context, spec workloadMatrixSpec, budget workloadBudget, preflight liveScenarioPreflightConfig, evidenceDir string, image plan.Image, recovery bool, shared *sharedWorkloadProject) ([]workloadResult, error) {
	h, repo, project, root, runner := run.h, run.repo, run.project, run.root, run.runner
	t, commit, cliHash, sidecarHash := h.t, run.commit, run.cliHash, run.sidecarHash
	var err error
	publicWorkload := !recovery && spec.Row.Purpose == "representative-workload"
	requiresFP8 := spec.Row.NativeFP8
	captureSince := budget.Started.Add(-time.Minute)
	if shared != nil {
		captureSince = shared.rowStarted
	}
	scope := liveInventoryScope{ProjectID: project.ProjectID, Region: project.Region, Profile: project.Profile}
	client := &http.Client{Timeout: 2 * time.Minute}
	var imageIdentity concurrentImageIdentity
	var serviceIdentity concurrentServiceIdentity
	var scenario concurrentServicesScenario
	var token, oldToken string
	var clientIP, finalClientIP string
	var privateOutputs []string
	var serviceStarted time.Time
	var replacementID string
	var generator *workloadGenerator
	generatorClean := false
	overlapEvidence := workloadOverlapEvidence{Control: spec.Row.OverlapControl, State: "not-run"}
	var point *campaignActive
	var prefix []workloadResult
	if shared != nil && shared.active != nil {
		point = shared.active
		serviceStarted = point.Started
		overlapEvidence = point.Overlap
	}
	if publicWorkload {
		if shared != nil && shared.generator != nil {
			generator = shared.generator
		} else {
			generator, err = newWorkloadGenerator(runner, scope, project.AccountID)
			if err != nil {
				return nil, err
			}
		}
		if shared == nil {
			t.Cleanup(func() {
				if generatorClean {
					return
				}
				ctx, cancel := context.WithTimeout(context.Background(), spec.CleanupTimeout)
				defer cancel()
				if err := generator.cleanupAndRevoke(ctx); err != nil {
					t.Errorf("generator fallback cleanup failed: %v", err)
				}
			})
		} else {
			shared.generator = generator
		}
	}
	disableThinking := spec.Row.DisableThinking
	keyRate := 60
	wantDType := spec.Row.ExecutionDType
	serviceWindow := time.Duration(spec.Row.ServiceMinutes) * time.Minute
	recoveryWindow := time.Duration(spec.Row.RecoveryMinutes) * time.Minute
	if publicWorkload {
		keyRate = 600
	}

	checkCandidate := func(ctx context.Context, requireStandard bool) error {
		if err := budget.check(time.Now()); err != nil {
			return err
		}
		result := liveCandidatePreflightRunner(h)(ctx)
		if result == nil || result.ExitCode != 0 || result.Err != nil || !strings.Contains(result.Output, "Result: READY") {
			return fmt.Errorf("strict cloud preflight was not ready")
		}
		if requireStandard && !strings.Contains(result.Output, ec2quota.FamilyStandard.QuotaName()) {
			return fmt.Errorf("strict preflight did not report pending Standard vCPU demand")
		}
		return nil
	}
	provision := []workloadStep{
		{Name: "image build and resume", Run: func(ctx context.Context) error {
			ctx, cancel := context.WithTimeout(ctx, 180*time.Minute)
			defer cancel()
			identity, err := runWorkloadImageBuild(ctx, h, repo, image, true)
			if err != nil {
				return err
			}
			imageIdentity = identity
			if err := verifyWorkloadSidecar(ctx, runner, scope, repo, sidecarHash, t.TempDir()); err != nil {
				return err
			}
			return waitForWorkloadWorkerTermination(ctx, runner, scope, identity.WorkerInstance, 10*time.Second)
		}},
		{Name: "network edge", Run: func(ctx context.Context) error {
			ctx, cancel := context.WithTimeout(ctx, 20*time.Minute)
			defer cancel()
			add := h.RunLiveContext(ctx, "network", "edge", "add", "--nat-mode", "single")
			if add.ExitCode != 0 {
				return fmt.Errorf("plan network edge")
			}
			apply := h.RunLiveContextAttached(ctx, "deploy", "--yes", "--wait-services")
			if apply.ExitCode != 0 {
				if strings.Contains(apply.Output, "AWS SSO session expired or not logged in") {
					return fmt.Errorf("deploy network edge: AWS SSO session expired or not logged in")
				}
				return fmt.Errorf("deploy network edge")
			}
			return nil
		}},
		{Name: "service and resume", Run: func(ctx context.Context) error {
			ctx, cancel := context.WithTimeout(ctx, serviceWindow)
			defer cancel()
			var serviceID string
			if point != nil {
				p, readErr := repo.ReadPlan()
				if readErr != nil {
					return readErr
				}
				scenario, err = overlapGraph(p, spec, point)
				if err != nil {
					return err
				}
				serviceID = scenario.Services[0].ID
			} else {
				add := h.RunLiveContext(ctx, "service", "add", image.ID, "--name", "workload-qualification", "--instance-type", spec.Row.InstanceType, "--min-instances", "1", "--max-instances", "1", "--yes")
				serviceID = h.ExtractIDWithPrefix(add.Output, "srv")
				if add.ExitCode != 0 || validateLiveComponentID(common.ComponentKindService, serviceID) != nil {
					return fmt.Errorf("plan service")
				}
				endpoint := h.RunLiveContext(ctx, "endpoint", "add", serviceID, "--name", "qualification", "--with-key=qualification", "--rate-limit", strconv.Itoa(keyRate), "--yes")
				if endpoint.ExitCode != 0 {
					return fmt.Errorf("plan endpoint and key")
				}
				p, err := repo.ReadPlan()
				if err != nil {
					return fmt.Errorf("read service graph")
				}
				if shared != nil {
					st, readErr := repo.ReadState()
					if readErr != nil || shared.verifyImages(p, st) != nil {
						return fmt.Errorf("image inventory changed before service deployment")
					}
					p.Images = []plan.Image{image}
				}
				scenario, err = validateWorkloadServiceGraph(image.ID, spec.Row.InstanceType, keyRate, p)
				if err != nil {
					return err
				}
				if shared != nil {
					err = shared.preflight(ctx, preflight)
				} else {
					_, err = runLiveScenarioPreflight(ctx, preflight, liveScenarioPreflightDeps{Process: runner, RunCandidate: liveCandidatePreflightRunner(h)})
				}
				if err != nil {
					return err
				}
				serviceStarted = time.Now().UTC().Add(-time.Minute)
				point = &campaignActive{Row: spec.Row.ID, Started: serviceStarted, Overlap: overlapEvidence, Watch: true}
			}
			if !point.Watch {
				serviceIdentity, err = shared.currentService(ctx, scenario, false)
			} else {
				serviceIdentity, err = runWorkloadServiceDeploy(ctx, h, repo, runner, scope, scenario, true, shared, point)
			}
			if err != nil {
				if errors.Is(err, errActiveExpired) {
					return err
				}
				if publicWorkload {
					diagnosticCtx, diagnosticCancel := context.WithTimeout(workCtx, 3*time.Minute)
					diagnosticErr := captureWorkloadServiceBootDiagnostic(diagnosticCtx, runner, scope, serviceID, evidenceDir)
					diagnosticCancel()
					if diagnosticErr != nil {
						_ = os.WriteFile(filepath.Join(evidenceDir, "service-boot-diagnostic-unavailable.txt"), []byte("Service boot diagnostic was unavailable.\n"), 0600)
					}
				}
				return err
			}
			if shared != nil && !shared.disableActive && point.Watch {
				next := *point
				next.Watch = false
				next.ServiceHash = activeDigest(serviceIdentity)
				point = &next
				if err := shared.saveActive(saveService, point); err != nil {
					return err
				}
			}
			token, err = readLiveKeySecret(ctx, runner, scope, serviceIdentity.KeyID, serviceIdentity.KeySecretARN)
			if err != nil {
				if shared != nil && shared.holdActive && errors.Is(err, errReadExpired) {
					return errActiveExpired
				}
				return err
			}
			clientIP, err = fetchWorkloadClientIP(ctx, client, serviceIdentity.EndpointURL)
			return err
		}},
	}
	checks := []workloadStep{
		{Name: "authenticated API and streaming", AbortOnFailure: true, Run: func(ctx context.Context) error {
			_, err := assertWorkloadAPICapture(ctx, client, serviceIdentity.EndpointURL, token, disableThinking, &privateOutputs)
			return err
		}},
		{Name: "usage and privacy schema", Run: func(ctx context.Context) error {
			base := workloadUsageExpectation{ServiceID: serviceIdentity.ServiceID, EndpointID: serviceIdentity.EndpointID, KeyID: serviceIdentity.KeyID, Route: "/v1/chat/completions", Method: "POST"}
			stream := base
			stream.Stream = true
			models := base
			models.Route = "/v1/models"
			models.Method = "GET"
			values := append([]string{token, clientIP, workloadSyntheticPrompt}, privateOutputs...)
			wait, cancel := context.WithTimeout(ctx, 6*time.Minute)
			defer cancel()
			return waitForWorkloadUsage(wait, runner, scope, serviceIdentity.ServiceID, serviceStarted, []workloadUsageExpectation{base, stream, models}, values, 10*time.Second)
		}},
		{Name: "initial CUDA startup", AbortOnFailure: true, Run: func(ctx context.Context) error {
			wait, cancel := context.WithTimeout(ctx, 8*time.Minute)
			defer cancel()
			_, err := waitForModelDiversityStartupLogReview(wait, runner, scope, serviceIdentity.ServiceID, serviceIdentity.LogGroupName, serviceStarted)
			return err
		}},
		{Name: "context boundary", Run: func(ctx context.Context) error {
			wait, cancel := context.WithTimeout(ctx, 15*time.Minute)
			defer cancel()
			_, err := assertWorkloadContextBoundary(wait, client, serviceIdentity.EndpointURL, token, spec.MaxModelLen, disableThinking, &privateOutputs)
			return err
		}},
		{Name: "initial operational privacy and execution dtype", Run: func(ctx context.Context) error {
			values := append([]string{token, clientIP, workloadSyntheticPrompt, strings.Repeat("x ", 128)}, privateOutputs...)
			review, err := reviewWorkloadOperationalLogs(ctx, runner, scope, serviceIdentity.ServiceID, serviceIdentity.InstanceIDs[0], serviceStarted, values)
			if err != nil {
				return err
			}
			if !containsWorkloadDType(review.DTypes, wantDType) {
				return fmt.Errorf("startup did not report expected execution dtype")
			}
			if requiresFP8 && !review.FP8 {
				return fmt.Errorf("startup did not establish native FP8 quantization")
			}
			return nil
		}},
		{Name: "settled no-op", Run: func(ctx context.Context) error {
			p := h.RunLiveContext(ctx, "plan")
			if p.ExitCode != 0 || !strings.Contains(p.Output, "Result: NO CHANGES (0 operations)") {
				return fmt.Errorf("settled plan was not a no-op")
			}
			d := h.RunLiveContextAttached(ctx, "deploy", "--yes", "--wait-services")
			if d.ExitCode != 0 || !strings.Contains(d.Output, "Result: NO CHANGES (0 operations)") {
				return fmt.Errorf("settled deploy was not a no-op")
			}
			return nil
		}},
		{Name: "key rate limit and restoration", AbortOnFailure: true, Run: func(ctx context.Context) error {
			return runWorkloadRateLimit(ctx, h, client, serviceIdentity, token, keyRate, 4*time.Minute)
		}},
		{Name: "key rotation", AbortOnFailure: true, Run: func(ctx context.Context) error {
			oldToken = token
			var err error
			token, err = runWorkloadKeyRotation(ctx, h, runner, client, scope, serviceIdentity, oldToken)
			return err
		}},
		{Name: "scale to zero and restore", AbortOnFailure: true, Run: func(ctx context.Context) error {
			ctx, cancel := context.WithTimeout(ctx, recoveryWindow)
			defer cancel()
			beforeRestore := func(ctx context.Context) error {
				if err := budget.check(time.Now()); err != nil {
					return err
				}
				if err := requireAppliedGVTQuota(ctx, runner, scope, spec.MaxGVTvCPUs); err != nil {
					return err
				}
				return checkLiveGVTvCPUCeiling(ctx, runner, project, spec.Row.InstanceType, 1, spec.MaxGVTvCPUs)
			}
			if err := runWorkloadScaleZeroRestore(ctx, h, runner, scope, serviceIdentity, beforeRestore); err != nil {
				return err
			}
			stateNow, err := repo.ReadState()
			if err != nil {
				return fmt.Errorf("read restored service state")
			}
			ids, err := concurrentServiceIdentities(stateNow, scenario, true)
			if err != nil || len(ids) != 1 {
				return fmt.Errorf("restored service is not active")
			}
			ids, err = waitForConcurrentServiceInstances(ctx, runner, scope, ids)
			if err != nil || len(ids[0].InstanceIDs) != 1 {
				return fmt.Errorf("restored service instance is missing")
			}
			if ids[0].ASGName != serviceIdentity.ASGName || ids[0].TargetGroupARN != serviceIdentity.TargetGroupARN || ids[0].InstanceIDs[0] == serviceIdentity.InstanceIDs[0] {
				return fmt.Errorf("scale restore did not preserve the service stack with a replacement instance")
			}
			replacementID = ids[0].InstanceIDs[0]
			_, err = assertWorkloadAPICapture(ctx, client, serviceIdentity.EndpointURL, token, disableThinking, &privateOutputs)
			return err
		}},
		{Name: "replacement operational privacy and execution dtype", Run: func(ctx context.Context) error {
			var err error
			finalClientIP, err = fetchWorkloadClientIP(ctx, client, serviceIdentity.EndpointURL)
			if err != nil {
				return err
			}
			values := append([]string{token, oldToken, clientIP, finalClientIP, workloadSyntheticPrompt, strings.Repeat("x ", 128)}, privateOutputs...)
			if replacementID == "" {
				return fmt.Errorf("replacement identity was not captured")
			}
			second, err := reviewWorkloadOperationalLogs(ctx, runner, scope, serviceIdentity.ServiceID, replacementID, serviceStarted, values)
			if err != nil {
				return err
			}
			if !containsWorkloadDType(second.DTypes, wantDType) {
				return fmt.Errorf("replacement startup did not report expected execution dtype")
			}
			if requiresFP8 && !second.FP8 {
				return fmt.Errorf("replacement startup did not establish native FP8 quantization")
			}
			if finalClientIP != clientIP {
				return fmt.Errorf("client IP changed during the run; privacy review requires manual inspection")
			}
			return nil
		}},
		{Name: "model worker failure and retry", AbortOnFailure: true, Run: func(ctx context.Context) error {
			ctx, cancel := context.WithTimeout(ctx, 40*time.Minute)
			defer cancel()
			check := func(ctx context.Context) error {
				p, err := repo.ReadPlan()
				if err != nil {
					return err
				}
				pending := false
				for _, m := range p.Models {
					if m.Name == "failure-retry-fixture" {
						pending = true
					}
				}
				return checkCandidate(ctx, pending)
			}
			return runWorkloadModelFailureRetry(ctx, h, repo, runner, scope, project.AccountID, check, check)
		}},
	}
	if publicWorkload {
		extra := []workloadStep{
			{Name: "text-only media rejection and no fetch", Run: func(ctx context.Context) error {
				model, _, err := waitForLiveModelList(ctx, client, serviceIdentity.EndpointURL, token)
				if err != nil {
					return err
				}
				if shared != nil && shared.active != nil {
					return shared.runMedia(ctx, serviceIdentity.InstanceIDs[0], generator.token, func(url string) error {
						_, e := assertWorkloadTextOnlyAPI(ctx, client, serviceIdentity.EndpointURL, token, model, url, disableThinking)
						return e
					})
				}
				probeURL, stop, err := startWorkloadMediaProbe(ctx, runner, scope, serviceIdentity.InstanceIDs[0], generator.token)
				if err == nil {
					_, err = assertWorkloadTextOnlyAPI(ctx, client, serviceIdentity.EndpointURL, token, model, probeURL, disableThinking)
				}
				if stop == nil {
					return err
				}
				cleanupCtx, cancel := context.WithTimeout(workCtx, 3*time.Minute)
				defer cancel()
				hit, cleanupErr := stop(cleanupCtx)
				if hit {
					cleanupErr = errors.Join(cleanupErr, fmt.Errorf("runtime fetched rejected media"))
				}
				return errors.Join(err, cleanupErr)
			}},
			{Name: "regional workload measurement", Run: func(ctx context.Context) (retErr error) {
				ctx, cancel := context.WithTimeout(ctx, 110*time.Minute)
				defer cancel()
				defer func() {
					if errors.Is(retErr, errActiveExpired) {
						return
					}
					cleanupCtx, cleanupCancel := context.WithTimeout(workCtx, 15*time.Minute)
					defer cleanupCancel()
					cleanupErr := generator.cleanupAndRevoke(cleanupCtx)
					generatorClean = cleanupErr == nil
					retErr = errors.Join(retErr, cleanupErr)
				}()
				model, _, err := waitForLiveModelList(ctx, client, serviceIdentity.EndpointURL, token)
				if err != nil {
					return err
				}
				current, err := repo.ReadState()
				if err != nil {
					return fmt.Errorf("read generator network state")
				}
				if shared != nil && shared.active != nil && shared.active.Benchmark != nil && shared.active.Benchmark.Complete() {
					data, e := shared.active.Benchmark.combine(scope.Region, spec)
					if e != nil {
						return e
					}
					return os.WriteFile(filepath.Join(evidenceDir, "measurement.json"), data, 0600)
				}
				if shared != nil && shared.active != nil && shared.active.Benchmark == nil {
					if err := shared.saveBenchmark(benchmarkProgress{Run: generator.token}); err != nil {
						return err
					}
				}
				hfSecretARN := ""
				if spec.Row.Gated {
					hfSecretARN, err = generator.allowGatedTokenizer(ctx, current, serviceIdentity.ServiceID)
					if err != nil {
						return err
					}
				}
				instance := generator.instanceID
				if instance == "" {
					instance, err = generator.launch(ctx, current, serviceIdentity.ServiceID)
					if err != nil {
						return err
					}
				}
				var journal *sharedWorkloadProject
				if shared != nil && shared.active != nil {
					journal = shared
					b := *shared.active.Benchmark
					b.Instance = instance
					if err := shared.saveBenchmark(b); err != nil {
						return err
					}
				}
				toolsRoot := root
				if shared != nil && os.Getenv("LVX_QUALIFICATION_FROZEN") == "1" {
					toolsRoot = filepath.Join(filepath.Dir(root), "runner")
				}
				data, measureErr := generator.measure(ctx, instance, filepath.Join(toolsRoot, "qualification", "scripts", "qualification_workload_measure.py"), serviceIdentity.EndpointURL, model, serviceIdentity.KeySecretARN, hfSecretARN, spec, journal)
				if len(data) > 0 {
					if err := os.WriteFile(filepath.Join(evidenceDir, "measurement.json"), data, 0600); err != nil {
						measureErr = errors.Join(measureErr, fmt.Errorf("save sanitized measurement"))
					}
				}
				return measureErr
			}},
			{Name: "two-instance overlap", AbortOnFailure: true, Run: func(ctx context.Context) error {
				ctx, cancel := context.WithTimeout(ctx, recoveryWindow)
				defer cancel()
				before := func(ctx context.Context) error {
					if !generatorClean {
						return fmt.Errorf("generator cleanup must complete before scaling")
					}
					if err := budget.check(time.Now()); err != nil {
						return err
					}
					if err := requireAppliedGVTQuota(ctx, runner, scope, spec.MaxGVTvCPUs); err != nil {
						return err
					}
					return checkLiveGVTvCPUCeiling(ctx, runner, project, spec.Row.InstanceType, 1, spec.MaxGVTvCPUs)
				}
				review := func(ctx context.Context, id string) error {
					values := append([]string{token, clientIP, workloadSyntheticPrompt}, privateOutputs...)
					deadline, cancel := context.WithTimeout(ctx, 8*time.Minute)
					defer cancel()
					for {
						result, err := reviewWorkloadOperationalLogs(deadline, runner, scope, serviceIdentity.ServiceID, id, serviceStarted, values)
						if err == nil && containsWorkloadDType(result.DTypes, wantDType) && (!requiresFP8 || result.FP8) {
							return nil
						}
						select {
						case <-deadline.Done():
							return fmt.Errorf("overlap startup or execution dtype not established")
						case <-time.After(10 * time.Second):
						}
					}
				}
				api := func(ctx context.Context) error {
					_, err := assertWorkloadAPICapture(ctx, client, serviceIdentity.EndpointURL, token, disableThinking, &privateOutputs)
					return err
				}
				if shared != nil && shared.active != nil {
					return shared.campaignOverlap(ctx, &serviceIdentity, before, review, api, &overlapEvidence)
				}
				return runWorkloadOverlap(ctx, h, runner, scope, serviceIdentity, before, review, api, &overlapEvidence)
			}},
		}
		if spec.Row.ReasoningProbe {
			reasoning := workloadStep{Name: "reasoning API", Run: func(ctx context.Context) error {
				_, err := assertWorkloadReasoningAPI(ctx, client, serviceIdentity.EndpointURL, token)
				return err
			}}
			extra = append(extra, reasoning)
		}
		checks = assembleWorkloadChecks(spec.Row, checks, extra)

	}
	if recovery {
		// Run only the single-instance API, startup, privacy, context and no-op
		// checks. Scaling, measurement and model staging are separate scenarios.
		checks = recoveryServiceChecks(checks)
		if len(checks) != 6 {
			t.Fatal("missing required recovery service checks")
		}
		recoverySteps := inferenceRecoverySteps(h, repo, runner, scope, spec, preflight, &image)
		provision = append(recoverySteps, provision...)
		overlapEvidence = workloadOverlapEvidence{State: "not-applicable"}
	}
	if shared != nil {
		imageIdentity = shared.ready[image.ID].identity
		provision = slices.DeleteFunc(provision, func(step workloadStep) bool {
			return step.Name == "network edge" || step.Name == "image build and resume"
		})
		checks = compatibilityChecks(checks)
	}
	var activeExpiry bool
	canSave := shared != nil && !shared.disableActive
	// The API checks feed private values into the privacy assertions. Refresh
	// them together if interrupted before those assertions have completed.
	if point != nil && !point.Watch && len(point.Passed) > 0 {
		prefix = resumePrefix(point.Passed)
		if err := provision[0].Run(workCtx); err != nil {
			return nil, err
		}
		if _, _, err := waitForLiveModelList(workCtx, client, serviceIdentity.EndpointURL, token); err != nil {
			return nil, err
		}
		if len(prefix) != len(point.Passed) {
			next := *point
			next.Passed = prefix
			point = &next
			if err := shared.saveActive(saveService, point); err != nil {
				return nil, err
			}
		}
		if point.Benchmark != nil && point.Benchmark.Complete() && point.Benchmark.Run == "" {
			data, err := point.Benchmark.combine(scope.Region, spec)
			if err != nil {
				return nil, err
			}
			if err := os.WriteFile(filepath.Join(evidenceDir, "measurement.json"), data, 0600); err != nil {
				return nil, err
			}
			generatorClean = true
		}
		provision = nil
		checks = checks[len(prefix)-1:]
	}
	var evidenceErr error
	rowCtx, stopRow := context.WithCancel(workCtx)
	defer stopRow()
	captureIndex := 0
	capture := func(label string, cause error) error {
		captureIndex++
		if cause != nil {
			h.t.Logf("Workload step failed. Check the private checkpoint at %s.", filepath.Join(evidenceDir, fmt.Sprintf("%03d", captureIndex)))
		}
		values := append([]string{token, oldToken, clientIP, finalClientIP, workloadSyntheticPrompt, strings.Repeat("x ", 128)}, privateOutputs...)
		captureCtx, captureCancel := context.WithTimeout(workCtx, time.Minute)
		defer captureCancel()
		return captureWorkloadEvidence(captureCtx, runner, scope, project.Dir, evidenceDir, captureIndex, label, serviceIdentity.ServiceID, captureSince, values, cause)
	}
	wrapEvidence := func(steps []workloadStep) []workloadStep {
		out := make([]workloadStep, len(steps))
		for i, step := range steps {
			out[i] = step
			fn := step.Run
			label := step.Name
			out[i].Run = func(ctx context.Context) error {
				started := time.Now()
				if canSave && shared.holdActive && shared.active != nil {
					if e := shared.checkReadAccess(ctx); errors.Is(e, errReadExpired) {
						activeExpiry = true
						stopRow()
						return errActiveExpired
					} else if e != nil {
						stopRow()
						return e
					}
				}
				var err error
				if shared != nil && shared.pipeline && label == "two-instance overlap" {
					err = shared.finishPrefetch(ctx, spec)
				}
				if err == nil {
					err = fn(ctx)
				}
				if err != nil && localCampaignAssertion(label) && shared != nil && shared.active != nil && shared.active.Prefetch != nil {
					if joinErr := shared.finishPrefetch(ctx, spec); joinErr != nil {
						stopRow()
						return errors.Join(err, joinErr)
					}
				}
				if canSave && errors.Is(err, errActiveExpired) && shared.holdActive && shared.active != nil {
					activeExpiry = true
					stopRow()
					return err
				}
				if err == nil && canSave {
					if shared.active != nil {
						point = shared.active
					}
					next := *point
					next.Overlap = overlapEvidence
					next.Media, next.Scale = nil, nil
					if label == "two-instance overlap" {
						next.ServiceHash = activeDigest(serviceIdentity)
					}
					next.Passed = append(slices.Clone(point.Passed), workloadResult{ID: workloadStepID(label), Name: label, Status: "PASS", ElapsedMS: time.Since(started).Milliseconds()})
					if label == "regional workload measurement" {
						next.Benchmark = &benchmarkProgress{Cells: point.Benchmark.Cells}
					}
					point = &next
					if e := shared.saveActive(saveService, point); e != nil {
						stopRow()
						return e
					}
				}
				if err == nil && canSave && label == "settled no-op" && shared.next != nil {
					err = shared.startPrefetch(ctx, spec)
					if errors.Is(err, errActiveExpired) && shared.holdActive && shared.active != nil && shared.active.Prefetch != nil {
						activeExpiry = true
						stopRow()
						return err
					}
				}
				if err != nil {
					if canSave {
						canSave = false
						if e := shared.invalidateActive(); e != nil {
							stopRow()
							return errors.Join(err, e)
						}
					}
					if captureErr := capture(label, err); captureErr != nil {
						evidenceErr = captureErr
						if shared != nil {
							stopRow()
						}
						return errors.Join(err, captureErr)
					}
				}
				return err
			}
		}
		return out
	}
	provision = wrapEvidence(provision)
	checks = wrapEvidence(checks)
	// An abort fails the run independently of the observed cleanup result.
	var controlErr error
	cleanup := workloadStep{Name: "cascade cleanup and absence", Run: func(ctx context.Context) error {
		if shared == nil {
			controlErr = budget.sealWindow()
		}
		captureErr := capture("before cleanup", nil)
		var generatorErr error
		if generator != nil && !generatorClean {
			if shared != nil {
				ctx = workCtx
			}
			generatorErr = generator.cleanupAndRevoke(ctx)
			generatorClean = generatorErr == nil
		}
		if shared != nil {
			if generatorClean {
				shared.generator = nil
			}
			if captureErr != nil || generatorErr != nil || evidenceErr != nil {
				return errors.Join(captureErr, generatorErr, evidenceErr)
			}
			if !canSave || shared.active == nil || len(shared.active.Passed) != len(checks)+len(provision)+len(prefix) {
				if e := shared.invalidateActive(); e != nil {
					return e
				}
			}
			err := shared.reset(workCtx, image.ID, imageIdentity, serviceIdentity)
			if errors.Is(err, errActiveExpired) && canSave && shared.holdActive {
				activeExpiry = true
			}
			return err
		}
		cleanupErr := cleanupWorkloadProject(ctx, h, repo, runner, scope, project.AccountID, imageIdentity, serviceIdentity)
		return errors.Join(captureErr, generatorErr, cleanupErr)
	}}
	if shared != nil {
		cleanup.Name = "row cleanup and shared project verification"
	}
	if recovery || shared != nil || budget.window != nil {
		observe := func(step workloadStep, cleanup bool) workloadStep {
			return recordWorkloadStep(step, cleanup, func(name, status string) error {
				err := recoveryEvent(evidenceDir, name, status)
				if recovery || shared != nil {
					return err
				}
				// The isolated test has no recovery dependency on progress events.
				if err != nil {
					t.Log("Cannot record isolated test progress")
				}
				return nil
			})
		}
		for i := range provision {
			provision[i] = observe(provision[i], false)
		}
		for i := range checks {
			checks[i] = observe(checks[i], false)
		}
		cleanup = observe(cleanup, true)
	}
	if shared != nil {
		reset := cleanup.Run
		cleanup.Run = func(ctx context.Context) error {
			if activeExpiry {
				return errActiveExpired
			}
			if canSave && shared.holdActive && shared.active != nil && errors.Is(shared.checkReadAccess(workCtx), errReadExpired) {
				activeExpiry = true
				return errActiveExpired
			}
			return reset(ctx)
		}
	}
	results, runErr := executeBoundedWorkload(rowCtx, spec, budget, provision, checks, cleanup)
	if activeExpiry {
		return nil, errActiveExpired
	}
	results = append(slices.Clone(prefix), results...)
	if controlErr != nil {
		runErr = errors.Join(runErr, controlErr)
	}
	for _, result := range results {
		t.Logf("%s: %s", result.Name, result.Status)
	}
	summary, err := json.MarshalIndent(map[string]any{"schema_version": 1, "inference_recovery": recovery, "shared_project": shared != nil, "campaign_id": spec.Campaign.CampaignID, "manifest_path": spec.ManifestPath, "manifest_sha256": spec.ManifestSHA256, "row": spec.Row.ID, "model": spec.Row.Model, "model_revision": spec.Revision, "runtime_version": spec.Campaign.RuntimeVersion, "runtime_digest": spec.RuntimeDigest, "source_commit": strings.TrimSpace(string(commit)), "cli_sha256": cliHash, "sidecar_sha256": sidecarHash, "overlap_control": overlapEvidence, "applicability": map[string]any{"reasoning_probe": map[string]any{"applicable": spec.Row.ReasoningProbe && !recovery, "reason": "selected by campaign capability"}, "media_rejection_probe": map[string]any{"applicable": spec.Row.MediaProbe && !recovery, "reason": "selected for text-only integration"}, "worker_failure_retry": map[string]any{"applicable": !publicWorkload && !recovery, "reason": "internal regression profile"}}, "results": results}, "", "  ")
	if err != nil || os.WriteFile(filepath.Join(evidenceDir, "results.json"), summary, 0600) != nil {
		return nil, fmt.Errorf("could not write private qualification result summary")
	}
	return results, runErr
}

func validateRegressionStart(spec workloadMatrixSpec, p plan.Project, s state.Project) (plan.Image, error) {
	if len(p.Images) != 1 || len(p.Models) != 0 || len(p.Services) != 0 || len(p.Endpoints) != 0 || len(p.Keys) != 0 || len(s.Images) != 0 || len(s.Models) != 0 || len(s.Services) != 0 || len(s.Endpoints) != 0 || len(s.Keys) != 0 || !p.Network.FoundationDesired() || p.Network.Foundation.OnDeploy != common.ActionCreate || p.Network.Edge.Enabled || p.Network.Edge.OnDeploy != "" || strings.TrimSpace(p.Credentials.DockerHub.Username) == "" {
		return plan.Image{}, fmt.Errorf("regression requires a fresh disposable image-only project")
	}
	if spec.Row.Gated && !p.Credentials.HuggingFace.Configured() {
		return plan.Image{}, fmt.Errorf("gated workload requires configured Hugging Face credentials")
	}
	if err := validateWorkloadImage(spec, p.Images[0]); err != nil {
		return plan.Image{}, err
	}
	return p.Images[0], nil
}

func validateRegressionServiceGraph(imageID, instanceType string, p plan.Project) (concurrentServicesScenario, error) {
	return validateWorkloadServiceGraph(imageID, instanceType, 60, p)
}

// Public measurement rows use a separately reviewed, higher per-key limit so
// authentication does not throttle the benchmark's bounded traffic.
func validateWorkloadServiceGraph(imageID, instanceType string, rateLimit int, p plan.Project) (concurrentServicesScenario, error) {
	if len(p.Images) != 1 || len(p.Services) != 1 || len(p.Endpoints) != 1 || len(p.Keys) != 1 {
		return concurrentServicesScenario{}, fmt.Errorf("workload requires exactly one service, endpoint and key")
	}
	s, e, k := p.Services[0], p.Endpoints[0], p.Keys[0]
	if rateLimit < 1 || p.Images[0].ID != imageID || s.ImageID != imageID || s.InstanceType != instanceType || s.GPU == nil || s.GPU.Count != 1 || s.GPU.InstanceType != instanceType || s.Scaling.MinInstances != 1 || s.Scaling.MaxInstances != 1 || !s.Logging.Usage.IsEnabled() || e.ServiceID != s.ID || e.Hostname != "" || e.PathPrefix != "/" || !e.RequiresAuth() || k.EndpointID != e.ID || k.RateLimitPerMin != rateLimit {
		return concurrentServicesScenario{}, fmt.Errorf("service graph differs from the approved fixed-capacity authenticated workload")
	}
	return concurrentServicesScenario{Image: p.Images[0], Services: []plan.Service{s}, Endpoints: map[string]plan.Endpoint{s.ID: e}, Keys: map[string]plan.Key{e.ID: k}}, nil
}

func containsWorkloadDType(values []string, expected string) bool {
	return len(values) == 1 && values[0] == expected
}

func requireAppliedGVTQuota(ctx context.Context, runner liveProcessRunner, scope liveInventoryScope, minimum int) error {
	if minimum <= 0 {
		return fmt.Errorf("approved G/VT ceiling is required")
	}
	base, err := liveAWSInventoryBaseArgs(scope)
	if err != nil || runner == nil {
		return fmt.Errorf("valid quota scope is required")
	}
	args := append([]string{"service-quotas", "get-service-quota", "--service-code", "ec2", "--quota-code", "L-DB2E81BA", "--query", "Quota.Value", "--output", "json"}, base...)
	output, err := runner.Run(ctx, "aws", args...)
	var quota float64
	if err != nil || json.Unmarshal(output, &quota) != nil || quota < float64(minimum) {
		return fmt.Errorf("applied G/VT quota does not cover the approved ceiling")
	}
	return nil
}

// Match the foundation's EC2 order before deploy. Once provisioned, only
// the actual public subnets determine where the image workers can launch.
func checkQualificationZones(ctx context.Context, runner liveProcessRunner, profile, region string, count int, network *state.NetworkAWS, types []string) error {
	if runner == nil || !liveAWSProfilePattern.MatchString(profile) || awsregion.Validate(region) != nil || len(types) == 0 || count < 3 || count > 4 {
		return fmt.Errorf("qualification requires four zones, or three in a three-zone region")
	}
	base := []string{"--region", region, "--profile", profile, "--output", "json", "--no-cli-pager"}
	var zones []string
	if network == nil {
		args := append([]string{"ec2", "describe-availability-zones", "--filters", "Name=region-name,Values=" + region, "Name=state,Values=available", "--query", "AvailabilityZones[].ZoneName"}, base...)
		data, err := runner.Run(ctx, "aws", args...)
		if err != nil || json.Unmarshal(data, &zones) != nil || min(len(zones), 4) != count {
			return fmt.Errorf("qualification zone count must match the first four available zones, or all three when only three are available")
		}
		zones = zones[:count]
	} else {
		for _, subnet := range network.Foundation.Subnets {
			if subnet.Public && subnet.ID != "" {
				zones = append(zones, subnet.AvailabilityZone)
			}
		}
	}
	seen := map[string]bool{}
	for _, zone := range zones {
		if len(zone) != len(region)+1 || !strings.HasPrefix(zone, region) || zone[len(region)] < 'a' || zone[len(region)] > 'z' || seen[zone] {
			return fmt.Errorf("expected distinct regional availability zones")
		}
		seen[zone] = true
	}
	if len(seen) != count {
		return fmt.Errorf("public subnet coverage differs from approved zone count")
	}
	checked := map[string]bool{}
	for _, typ := range types {
		if checked[typ] {
			continue
		}
		if typ == "" {
			return fmt.Errorf("missing qualification instance type")
		}
		args := append([]string{"ec2", "describe-instance-type-offerings", "--location-type", "availability-zone", "--filters", "Name=instance-type,Values=" + typ, "--query", "InstanceTypeOfferings[].Location"}, base...)
		data, err := runner.Run(ctx, "aws", args...)
		var offerings []string
		if err != nil || json.Unmarshal(data, &offerings) != nil {
			return fmt.Errorf("cannot check zone offerings for %s", typ)
		}
		for _, zone := range zones {
			if !slices.Contains(offerings, zone) {
				return fmt.Errorf("%s is not offered in selected zone %s", typ, zone)
			}
		}
		checked[typ] = true
	}
	return nil
}

func qualificationTypes(specs []workloadMatrixSpec, concurrency int) []string {
	var types []string
	for i, s := range specs {
		types = append(types, s.Row.InstanceType)
		if s.Row.Purpose == "representative-workload" {
			types = append(types, "c6i.large")
		}
		if s.Row.ID == "regression" || (concurrency == 2 && i > 0 && campaignPin(s) == campaignPin(specs[i-1])) {
			types = append(types, defaults.EC2TempWorkerInstanceTypeModelStaging)
		}
	}
	return types
}

func buildWorkloadCandidate(root, dir string) (string, string, string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	env := make([]string, 0, len(os.Environ()))
	for _, value := range os.Environ() {
		if strings.HasPrefix(value, "DOCKER_HUB_TOKEN=") || strings.HasPrefix(value, "HUGGING_FACE_TOKEN=") || strings.HasPrefix(value, "GOOS=") || strings.HasPrefix(value, "GOARCH=") || strings.HasPrefix(value, "CGO_ENABLED=") {
			continue
		}
		env = append(env, value)
	}
	cli := filepath.Join(dir, "lvx")
	cmd := exec.CommandContext(ctx, "go", "build", "-o", cli, ".")
	cmd.Dir = root
	cmd.Env = env
	if err := cmd.Run(); err != nil {
		return "", "", "", fmt.Errorf("build frozen CLI candidate")
	}
	sidecar := filepath.Join(dir, "lvx-auth-linux-amd64")
	cmd = exec.CommandContext(ctx, "go", "build", "-trimpath", "-ldflags=-s -w", "-o", sidecar, "./cmd/lvx-auth")
	cmd.Dir = root
	cmd.Env = append(append([]string(nil), env...), "GOOS=linux", "GOARCH=amd64", "CGO_ENABLED=0")
	if err := cmd.Run(); err != nil {
		return "", "", "", fmt.Errorf("build frozen authentication sidecar")
	}
	cliBytes, err := os.ReadFile(cli)
	if err != nil {
		return "", "", "", fmt.Errorf("read frozen CLI candidate")
	}
	sidecarBytes, err := os.ReadFile(sidecar)
	if err != nil {
		return "", "", "", fmt.Errorf("read frozen authentication sidecar")
	}
	cliSum, sidecarSum := sha256.Sum256(cliBytes), sha256.Sum256(sidecarBytes)
	return cli, fmt.Sprintf("%x", cliSum), fmt.Sprintf("%x", sidecarSum), nil
}

func verifyWorkloadSidecar(ctx context.Context, runner liveProcessRunner, scope liveInventoryScope, repo *repository.ProjectRepository, expectedHash, dir string) error {
	s, err := repo.ReadState()
	if err != nil || s.ID != scope.ProjectID || s.Provider.AWS == nil || s.Provider.AWS.Storage.BucketName == "" {
		return fmt.Errorf("sidecar verification requires project storage")
	}
	base, err := liveAWSInventoryBaseArgs(scope)
	if err != nil {
		return err
	}
	path := filepath.Join(dir, "sidecar")
	args := []string{"s3api", "get-object", "--bucket", s.Provider.AWS.Storage.BucketName, "--key", defaults.LvxAuthBinaryKey("amd64"), path, "--output", "json"}
	args = append(args, base...)
	var fetchErr error
	for attempt := 0; attempt < 3; attempt++ {
		if _, fetchErr = runner.Run(ctx, "aws", args...); fetchErr == nil {
			break
		}
		if attempt < 2 {
			select {
			case <-ctx.Done():
				return fmt.Errorf("retrieve deployed authentication sidecar: context ended")
			case <-time.After(5 * time.Second):
			}
		}
	}
	if expiredAWSRead(fetchErr) {
		return fmt.Errorf("retrieve deployed authentication sidecar: %w", errReadExpired)
	}
	if fetchErr != nil {
		// The production runner emits only a command, exit code, and a
		// fixed diagnostic category; do not print arbitrary runner errors.
		message := fetchErr.Error()
		for _, category := range []string{"expired AWS credentials", "expired AWS SSO session", "AWS credential retrieval failed", "AWS access denied", "S3 object missing", "S3 bucket missing", "AWS endpoint connection failed", "AWS request timed out"} {
			if strings.Contains(message, "("+category+")") {
				return fmt.Errorf("retrieve deployed authentication sidecar: %s", category)
			}
		}
		return fmt.Errorf("retrieve deployed authentication sidecar: AWS command failed")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("read deployed authentication sidecar")
	}
	sum := sha256.Sum256(data)
	if fmt.Sprintf("%x", sum) != expectedHash {
		return fmt.Errorf("deployed authentication sidecar does not match the frozen candidate")
	}
	return nil
}
