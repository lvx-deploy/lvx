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
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"gopkg.in/yaml.v3"

	"lvx-deploy/internal/catalog"
	"lvx-deploy/internal/inferencefix"
	"lvx-deploy/internal/inferencepolicy"
	"lvx-deploy/internal/repository"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/plan"
)

// TestInferenceRecoveryAWS owns one explicitly approved disposable project.
// It is not a full campaign pass. The ordinary matrix never triggers this failure.
func TestInferenceRecoveryAWS(t *testing.T) {
	skipUnlessLiveAWS(t)
	requireLiveAWSScenario(t, "LVX_E2E_AWS_RUN_INFERENCE_RECOVERY")
	if liveAWSScenarioOptedIn(os.Getenv, EnvE2EAWSRunWorkloadMatrix) || liveAWSScenarioOptedIn(os.Getenv, "LVX_E2E_AWS_RUN_RECOVERY_CLEANUP") {
		t.Fatal("select only the recovery scenario")
	}
	runWorkloadScenario(t, true)
}

func validateRecoveryScope(s workloadMatrixSpec, b workloadBudget) error {
	if s.Row.ID != "general-g6" || s.Campaign.RuntimeVersion != "v0.34.0" || s.Row.InstanceType != "g6.2xlarge" ||
		s.Row.MaxNumSeqs != 128 || s.MaxGPUInstances != 1 || s.MaxGVTvCPUs != 8 ||
		b.Uncapped || b.Completion || b.CeilingCents > 5000 || b.CleanupReserveCents < 1000 || b.HourlyEnvelopeCents < 300 || b.FixedEnvelopeCents < 1500 ||
		b.WorkDeadline.Sub(b.Started) > 8*time.Hour || s.CleanupTimeout != 2*time.Hour {
		return fmt.Errorf("recovery requires the reviewed single-GPU general-g6 case and bounded work and cleanup windows")
	}
	return b.validate()
}

func isolateRecoveryCatalog(t *testing.T) {
	t.Helper()
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal("resolve SSO home")
	}
	isolated := t.TempDir()
	// Keep the SSO session available without copying credentials or linking
	// the operator's .lvx-deploy directory into the test.
	if err := os.Symlink(filepath.Join(home, ".aws"), filepath.Join(isolated, ".aws")); err != nil {
		t.Fatal("isolate the test catalog")
	}
	t.Setenv("HOME", isolated)
}

func recoveryServiceChecks(checks []workloadStep) []workloadStep {
	var selected []workloadStep
	for _, check := range checks {
		switch check.Name {
		case "authenticated API and streaming", "usage and privacy schema", "initial CUDA startup", "context boundary", "initial operational privacy and execution dtype", "settled no-op":
			selected = append(selected, check)
		}
	}
	return selected
}

func inferenceRecoverySteps(h *TestHelper, repo *repository.ProjectRepository, runner liveProcessRunner, scope liveInventoryScope, spec workloadMatrixSpec, preflight liveScenarioPreflightConfig, image *plan.Image) []workloadStep {
	original := *image
	target := catalog.BuildTarget(original.Resolved.Model.Source, original.Resolved.Runtime, original.InstanceType)
	limit := strconv.Itoa(spec.Row.MaxNumSeqs)
	var learned inferencefix.Fix
	var recovered concurrentImageIdentity
	check := func(ctx context.Context) error {
		_, err := runLiveScenarioPreflight(ctx, preflight, liveScenarioPreflightDeps{Process: runner, RunCandidate: liveCandidatePreflightRunner(h)})
		return err
	}
	// Keep all pins and the context unchanged. Only the scheduler may differ.
	edit := func(ctx context.Context, n int) error {
		flag, arg := "--runtime-arg", "max-num-seqs="+strconv.Itoa(n)
		if n == 0 {
			flag, arg = "--remove-runtime-arg", "max-num-seqs"
		}
		if h.RunLiveContext(ctx, "image", "edit", original.ID, flag, arg).ExitCode != 0 {
			return fmt.Errorf("edit scheduler")
		}
		p, err := repo.ReadPlan()
		if err != nil || len(p.Images) != 1 || p.Images[0].ID != original.ID || p.Images[0].Resolved == nil {
			return fmt.Errorf("lost original image")
		}
		edited := p.Images[0]
		if edited.OnDeploy == common.ActionDelete || !maps.Equal(edited.Inference.RuntimeArgs, workloadRuntimeArgs(spec.MaxModelLen, n)) || !maps.Equal(edited.Resolved.Inference.RuntimeArgs, edited.Inference.RuntimeArgs) ||
			catalog.BuildTarget(edited.Resolved.Model.Source, edited.Resolved.Runtime, edited.InstanceType) != target ||
			edited.Resolved.TextOnly != original.Resolved.TextOnly || edited.Resolved.ReasoningParser != original.Resolved.ReasoningParser ||
			(edited.Resolved.Fingerprint == original.Resolved.Fingerprint) != (n == spec.Row.MaxNumSeqs) {
			return fmt.Errorf("unexpected scheduler retry plan")
		}
		return check(ctx)
	}
	return []workloadStep{
		{Name: recoveryFirstStep, Run: func(ctx context.Context) error {
			matches := inferencefix.Matches(target, nil, inferencefix.BuiltIn())
			if len(matches) != 1 || matches[0].Kind != inferencefix.Exact || matches[0].Inference.RuntimeArgs["max-num-seqs"] != limit {
				return fmt.Errorf("missing exact Community fix")
			}
			if rows, err := inferencefix.List(); err != nil || len(rows) != 0 {
				return fmt.Errorf("local catalog must start empty")
			}
			if err := edit(ctx, 0); err != nil {
				return err
			}
			result := h.RunLiveContextAttached(ctx, "deploy", "--yes", "--wait-services")
			if result.ExitCode == 0 || ctx.Err() != nil {
				return fmt.Errorf("expected a failed image build")
			}
			// A timeout, capacity error or failed AMI registration is not evidence.
			for {
				diag := h.RunLiveContext(ctx, "staging", "-v")
				s, err := repo.ReadState()
				if err != nil || len(s.Images) != 1 || s.Images[0].ID != original.ID {
					return fmt.Errorf("read failed image")
				}
				failed := s.Images[0]
				if failed.Build.Status != common.StagingTaskStatusFailed || inferencepolicy.BuildFailure(failed.Build.Error) != inferencepolicy.MambaCache ||
					failed.Build.Inputs == nil || !maps.Equal(failed.Build.Inputs.RuntimeArgs, workloadRuntimeArgs(spec.MaxModelLen, 0)) {
					return fmt.Errorf("did not reproduce default Mamba failure")
				}
				count, err := queryConcurrentServiceActiveProjectInstances(ctx, runner, scope)
				if err != nil {
					return err
				}
				if count == 0 && failed.CanRetune() {
					if diag.ExitCode != 0 {
						return fmt.Errorf("staging failed while checking diagnosis")
					}
					if !strings.Contains(diag.Output, "lvx image edit "+original.ID+" --runtime-arg max-num-seqs="+limit) {
						return fmt.Errorf("missing actionable scheduler diagnosis")
					}
					break
				}
				if failed.Build.Destination.AMIID != "" || len(failed.Build.Destination.RootSnapshotIDs) > 0 {
					return fmt.Errorf("failed attempt left artifacts")
				}
				select {
				case <-ctx.Done():
					return ctx.Err()
				case <-time.After(15 * time.Second):
				}
			}
			if rows, err := inferencefix.List(); err != nil || len(rows) != 0 {
				return fmt.Errorf("catalog changed before a successful retry")
			}
			return nil
		}},
		{Name: "same image retry and local save", Run: func(ctx context.Context) error {
			if err := edit(ctx, spec.Row.MaxNumSeqs); err != nil {
				return err
			}
			var err error
			recovered, err = runWorkloadImageBuild(ctx, h, repo, original, true)
			if err != nil {
				return err
			}
			if err := waitForWorkloadWorkerTermination(ctx, runner, scope, recovered.WorkerInstance, 10*time.Second); err != nil {
				return err
			}
			fixes, err := inferencefix.List()
			if err != nil || len(fixes) != 1 || fixes[0].InferenceTarget != target || fixes[0].Failure != inferencepolicy.MambaCache ||
				!maps.Equal(fixes[0].Inference.RuntimeArgs, common.RuntimeArgs{"max-num-seqs": limit}) {
				return fmt.Errorf("missing single-setting recovery")
			}
			learned = fixes[0]
			list := h.RunLiveContext(ctx, "ic", "list")
			shown := h.RunLiveContext(ctx, "ic", "show", learned.ID())
			var parsed inferencefix.Fix
			if list.ExitCode != 0 || !strings.Contains(list.Output, learned.ID()) || !strings.Contains(list.Output, "Local") ||
				shown.ExitCode != 0 || yaml.Unmarshal([]byte(shown.Output), &parsed) != nil || !reflect.DeepEqual(parsed, learned) {
				return fmt.Errorf("catalog inspection mismatch")
			}
			preview := h.RunLiveContext(ctx, "ic", "contribute", learned.ID())
			if preview.ExitCode != 0 || !strings.Contains(preview.Output, "Nothing was sent.") || !strings.Contains(preview.Output, "--runtime-arg max-num-seqs=[add sanitized value]") ||
				strings.Contains(preview.Output, target.RepoID) || strings.Contains(preview.Output, target.Revision) {
				return fmt.Errorf("unexpected contribution preview")
			}
			return nil
		}},
		{Name: "retire recovered image and verify absence", Run: func(ctx context.Context) error {
			if h.RunLiveContext(ctx, "image", "delete", original.ID, "--yes").ExitCode != 0 {
				return fmt.Errorf("plan first image removal")
			}
			if h.RunLiveContextAttached(ctx, "deploy", "--yes", "--wait-services").ExitCode != 0 {
				return fmt.Errorf("remove first image")
			}
			for {
				inv, err := queryConcurrentImageCloudInventory(ctx, runner, scope, recovered.SnapshotIDs)
				if err != nil {
					return err
				}
				if len(inv.ActiveWorkers)+len(inv.AMIs)+len(inv.Snapshots) == 0 {
					return nil
				}
				select {
				case <-ctx.Done():
					return ctx.Err()
				case <-time.After(15 * time.Second):
				}
			}
		}},
		{Name: "fresh image explicitly applies the suggested Local fix", Run: func(ctx context.Context) error {
			add := h.RunLiveContext(ctx, "image", "add", target.RepoID, "--name", "catalog-replay", "--runtime", string(target.Runtime)+"@"+target.Tag,
				"--instance-type", target.InstanceType, "--runtime-arg", "max-model-len="+strconv.Itoa(spec.MaxModelLen), "--yes")
			p, err := repo.ReadPlan()
			if add.ExitCode != 0 || !strings.Contains(add.Output, "Local catalog") || !strings.Contains(add.Output, "--runtime-arg max-num-seqs="+limit) || strings.Contains(add.Output, "Applied configuration fixes") ||
				err != nil || len(p.Images) != 1 || p.Images[0].ID == original.ID || !maps.Equal(p.Images[0].Inference.RuntimeArgs, workloadRuntimeArgs(spec.MaxModelLen, 0)) {
				return fmt.Errorf("new image did not leave the Local suggestion unapplied")
			}
			freshID := p.Images[0].ID
			apply := h.RunLiveContext(ctx, "image", "edit", freshID, "--runtime-arg", "max-num-seqs="+limit, "--yes")
			p, err = repo.ReadPlan()
			if apply.ExitCode != 0 || err != nil || len(p.Images) != 1 || p.Images[0].ID != freshID || validateWorkloadImage(spec, p.Images[0]) != nil ||
				p.Images[0].Resolved.Fingerprint != original.Resolved.Fingerprint {
				return fmt.Errorf("new image did not pin the explicit fix")
			}
			*image = p.Images[0]
			// Removing a local entry cannot change the newly pinned image.
			if h.RunLiveContext(ctx, "ic", "remove", learned.ID()).ExitCode != 0 {
				return fmt.Errorf("remove test fix")
			}
			local, err := inferencefix.List()
			matches := inferencefix.Matches(target, local, inferencefix.BuiltIn())
			if err != nil || len(local) != 0 || len(matches) != 1 || matches[0].Source != "Community catalog" || matches[0].Kind != inferencefix.Exact {
				return fmt.Errorf("missing Community fallback")
			}
			after, err := repo.ReadPlan()
			if err != nil || len(after.Images) != 1 || after.Images[0].ID != image.ID || validateWorkloadImage(spec, after.Images[0]) != nil || after.Images[0].Resolved.Fingerprint != image.Resolved.Fingerprint {
				return fmt.Errorf("removing local fix changed the pinned image")
			}
			return check(ctx)
		}},
	}
}

func TestRecoveryQualificationBounds(t *testing.T) {
	start := time.Now()
	spec := workloadMatrixSpec{Campaign: workloadCampaign{RuntimeVersion: "v0.34.0"}, Row: workloadMatrixRow{ID: "general-g6", InstanceType: "g6.2xlarge", MaxNumSeqs: 128}, MaxGPUInstances: 1, MaxGVTvCPUs: 8, CleanupTimeout: 2 * time.Hour}
	budget := workloadBudget{CeilingCents: 5000, HourlyEnvelopeCents: 300, FixedEnvelopeCents: 1500, CleanupReserveCents: 1000, Started: start, WorkDeadline: start.Add(8 * time.Hour)}
	if err := validateRecoveryScope(spec, budget); err != nil {
		t.Fatal(err)
	}
	for _, change := range []func(*workloadMatrixSpec, *workloadBudget){
		func(s *workloadMatrixSpec, _ *workloadBudget) { s.MaxGPUInstances++ },
		func(s *workloadMatrixSpec, _ *workloadBudget) { s.Row.ID = "general-g5" },
		func(s *workloadMatrixSpec, _ *workloadBudget) { s.CleanupTimeout = time.Hour },
		func(_ *workloadMatrixSpec, b *workloadBudget) { b.WorkDeadline = b.WorkDeadline.Add(time.Minute) },
		func(_ *workloadMatrixSpec, b *workloadBudget) { b.CeilingCents++ },
		func(_ *workloadMatrixSpec, b *workloadBudget) { b.CleanupReserveCents-- },
	} {
		s, b := spec, budget
		change(&s, &b)
		if validateRecoveryScope(s, b) == nil {
			t.Fatal("accepted out-of-scope recovery run")
		}
	}
}
