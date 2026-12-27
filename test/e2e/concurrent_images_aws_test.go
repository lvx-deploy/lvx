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
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
	"time"

	"lvx-deploy/internal/awsregion"
	"lvx-deploy/internal/defaults"
	awstags "lvx-deploy/internal/deploy/providers/aws/tags"
	"lvx-deploy/internal/repository"
	"lvx-deploy/internal/types/common"
	plantypes "lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

var liveSnapshotIDPattern = regexp.MustCompile(`^snap-[0-9a-f]{8,17}$`)

const (
	concurrentImagesQwenRepo     = "Qwen/Qwen2.5-0.5B-Instruct"
	concurrentImagesQwenRevision = "7ae557604adf67be50417f59c2c2f167def9a775"
	concurrentImagesRuntimeTag   = "v0.32.0"
	concurrentImagesInstanceType = "g5.xlarge"
)

type concurrentImagesScenario struct {
	Images []plantypes.Image
}

type concurrentImageIdentity struct {
	ImageID        string
	TaskID         string
	WorkerInstance string
	LogGroup       string
	LogStream      string
	AMI            string
	SnapshotIDs    []string
}

// TestConcurrentImagesAWS owns the Phase 3.2 live row. It requires a freshly
// bootstrapped disposable project whose reviewed plan already contains exactly
// two pending qualified image builds. Every ordinary test run skips it.
func TestConcurrentImagesAWS(t *testing.T) {
	skipUnlessLiveAWS(t)
	requireLiveAWSScenario(t, EnvE2EAWSRunConcurrentImages)

	h := NewAWSTestHelper(t)
	project := requireAWSProject(t)
	repo := repository.NewWithPaths(
		filepath.Join(project.Dir, defaults.PlanFileName),
		filepath.Join(project.Dir, defaults.StateFileName),
	)
	planProject, err := repo.ReadPlan()
	if err != nil {
		t.Fatal("read concurrent-image plan")
	}
	stateProject, err := repo.ReadState()
	if err != nil {
		t.Fatal("read concurrent-image state")
	}
	scenario, err := validateConcurrentImagesScenario(planProject, stateProject)
	if err != nil {
		t.Fatal(err)
	}

	// Repeat the complete non-mutating gate inside the resource-owning test so a
	// caller cannot run this row while bypassing TestLiveAWSScenarioPreflight.
	sourceRoot, err := livePreflightSourceRoot()
	if err != nil {
		t.Fatal("resolve source checkout for concurrent-image preflight")
	}
	preflightConfig, err := loadLiveScenarioPreflightConfig(sourceRoot, os.Getenv)
	if err != nil {
		t.Fatal(err)
	}
	preflightCtx, preflightCancel := context.WithTimeout(context.Background(), 3*time.Minute)
	_, err = runLiveScenarioPreflight(preflightCtx, preflightConfig, liveScenarioPreflightDeps{
		Process:      execLiveProcessRunner{},
		RunCandidate: liveCandidatePreflightRunner(h),
	})
	preflightCancel()
	if err != nil {
		t.Fatal(err)
	}

	recorder := newLiveComponentRecorder()
	for _, image := range scenario.Images {
		if err := recorder.Record(common.ComponentKindImage, image.ID); err != nil {
			t.Fatal(err)
		}
	}
	disarmFailureCleanup := registerLiveFailureCleanup(t, liveFailureCleanup{
		Target: liveCleanupTarget{
			ProjectID:   project.ProjectID,
			Kind:        common.ComponentKindProject,
			ComponentID: project.ProjectID,
		},
		Timeout: 60 * time.Minute,
		Action: func(ctx context.Context, _ liveCleanupTarget) error {
			latest, readErr := repo.ReadState()
			needsCancel := readErr != nil || state.HasActiveImageBuildWorkers(latest.Images)
			if !needsCancel && latest.Provider.AWS != nil {
				needsCancel = latest.Provider.AWS.TempEC2Workers.HasActiveStagingWorkers()
			}
			if needsCancel {
				var cancelResult *CmdResult
				for attempt := 0; attempt < 3; attempt++ {
					cancelResult = h.RunLiveContext(ctx, "staging", "cancel", "--all", "--yes")
					if cancelResult.ExitCode == 0 {
						break
					}
					if !strings.Contains(cancelResult.Output, "DependencyViolation") {
						return fmt.Errorf("failure cleanup cancel exited with code %d:\n%s", cancelResult.ExitCode, cancelResult.Output)
					}
					select {
					case <-ctx.Done():
						return ctx.Err()
					case <-time.After(15 * time.Second):
					}
				}
				if cancelResult == nil || cancelResult.ExitCode != 0 {
					return fmt.Errorf("failure cleanup cancellation did not settle:\n%s", cancelResult.Output)
				}
			}
			var deletePlan *CmdResult
			for attempt := 0; attempt < 6; attempt++ {
				deletePlan = h.RunLiveContext(ctx, "project", "delete", "--cascade", "--yes")
				if deletePlan.ExitCode == 0 {
					break
				}
				_ = h.RunLiveContext(ctx, "staging")
				select {
				case <-ctx.Done():
					return ctx.Err()
				case <-time.After(5 * time.Second):
				}
			}
			if deletePlan == nil || deletePlan.ExitCode != 0 {
				return fmt.Errorf("failure cleanup cascade planning did not settle:\n%s", deletePlan.Output)
			}
			result := h.RunLiveContextAttached(ctx, "deploy", "--yes", "--keep-local-files")
			if result.ExitCode != 0 {
				return fmt.Errorf("failure cleanup deploy exited with code %d:\n%s", result.ExitCode, result.Output)
			}
			return nil
		},
	})

	detachMarkers := make([]string, 0, len(scenario.Images))
	for _, image := range scenario.Images {
		detachMarkers = append(detachMarkers, fmt.Sprintf("[✓] %s (%s): 1/12 Booting image build worker", image.Name, image.ID))
	}
	initialCtx, initialCancel := context.WithTimeout(context.Background(), 20*time.Minute)
	initial := h.RunLiveContextDetachAfter(initialCtx, detachMarkers, "deploy", "--yes")
	initialCancel()
	if initial.ExitCode != 0 {
		t.Fatalf("initial concurrent-image deploy exited with code %d:\n%s", initial.ExitCode, initial.Output)
	}
	if strings.Count(initial.Output, "Staging Auth Sidecar Binaries") != 1 {
		t.Fatal("initial deploy did not contain exactly one shared auth-binary preparation phase")
	}
	for _, forbidden := range []string{"Image build complete", "Deployment complete"} {
		if strings.Contains(initial.Output, forbidden) {
			t.Fatalf("detached deploy printed a false %q footer", forbidden)
		}
	}
	if !strings.Contains(initial.Output, "resume in-flight deployment watch") {
		t.Fatal("initial deploy did not detach with a resume instruction")
	}

	afterDetach, err := repo.ReadState()
	if err != nil {
		t.Fatal("read state after concurrent-image detach")
	}
	detachedIdentities, err := concurrentImageIdentities(afterDetach, scenario.Images, false)
	if err != nil {
		t.Fatal(err)
	}
	if err := validateDistinctConcurrentImageIdentities(detachedIdentities, false); err != nil {
		t.Fatal(err)
	}

	checkpointCtx, checkpointCancel := context.WithTimeout(context.Background(), 20*time.Minute)
	checkpoint := h.RunLiveContextDetachAfter(checkpointCtx, detachMarkers, "deploy", "--yes")
	checkpointCancel()
	if checkpoint.ExitCode != 0 {
		t.Fatalf("resume checkpoint exited with code %d:\n%s", checkpoint.ExitCode, checkpoint.Output)
	}
	if !strings.Contains(checkpoint.Output, "Resuming In-flight Deployment Watch") {
		t.Fatalf("second deploy did not classify the session as a resume:\n%s", checkpoint.Output)
	}
	if strings.Contains(checkpoint.Output, "Are you sure you want to proceed with deploying these changes?") {
		t.Fatal("resume unexpectedly rendered the apply confirmation")
	}
	afterReattach, err := repo.ReadState()
	if err != nil {
		t.Fatal("read state after concurrent-image reattach")
	}
	reattachedIdentities, err := concurrentImageIdentities(afterReattach, scenario.Images, false)
	if err != nil {
		t.Fatal(err)
	}
	if err := validateDistinctConcurrentImageIdentities(reattachedIdentities, false); err != nil {
		t.Fatal(err)
	}
	if err := requireStableConcurrentImageIdentities(detachedIdentities, reattachedIdentities); err != nil {
		t.Fatal(err)
	}

	resumeCtx, resumeCancel := context.WithTimeout(context.Background(), 75*time.Minute)
	resumed := h.RunLiveContextAttached(resumeCtx, "deploy", "--yes")
	resumeCancel()
	if resumed.ExitCode != 0 {
		t.Fatalf("attached resume exited with code %d:\n%s", resumed.ExitCode, resumed.Output)
	}
	if !strings.Contains(resumed.Output, "Resuming In-flight Deployment Watch") {
		t.Fatalf("attached deploy did not classify the session as a resume:\n%s", resumed.Output)
	}

	afterResume, err := repo.ReadState()
	if err != nil {
		t.Fatal("read state after concurrent-image resume")
	}
	readyIdentities, err := concurrentImageIdentities(afterResume, scenario.Images, true)
	if err != nil {
		t.Fatal(err)
	}
	if err := validateDistinctConcurrentImageIdentities(readyIdentities, true); err != nil {
		t.Fatal(err)
	}

	settledPlan := h.RunLive("plan")
	if settledPlan.ExitCode != 0 || !strings.Contains(settledPlan.Output, "Result: NO CHANGES (0 operations)") {
		t.Fatalf("settled concurrent-image plan was not a no-op:\n%s", settledPlan.Output)
	}
	settledDeploy := h.RunLive("deploy", "--yes")
	if settledDeploy.ExitCode != 0 || !strings.Contains(settledDeploy.Output, "Result: NO CHANGES (0 operations)") {
		t.Fatalf("settled concurrent-image deploy was not a no-op:\n%s", settledDeploy.Output)
	}

	deletePlan := h.RunLive("project", "delete", "--cascade", "--yes")
	if deletePlan.ExitCode != 0 {
		t.Fatalf("concurrent-image cascade planning exited with code %d:\n%s", deletePlan.ExitCode, deletePlan.Output)
	}
	teardownCtx, teardownCancel := context.WithTimeout(context.Background(), 45*time.Minute)
	teardown := h.RunLiveContextAttached(teardownCtx, "deploy", "--yes", "--keep-local-files")
	teardownCancel()
	if teardown.ExitCode != 0 {
		t.Fatalf("concurrent-image teardown exited with code %d:\n%s", teardown.ExitCode, teardown.Output)
	}
	disarmFailureCleanup()

	audit := h.RunLive("project", "audit")
	if audit.ExitCode != 0 || !strings.Contains(audit.Output, "No orphaned resources found") {
		t.Fatal("post-teardown audit was not clean")
	}
	cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 8*time.Minute)
	err = waitForConcurrentImageCloudAbsence(cleanupCtx, execLiveProcessRunner{}, liveInventoryScope{
		ProjectID: project.ProjectID,
		Region:    project.Region,
		Profile:   project.Profile,
	}, readyIdentities)
	cleanupCancel()
	if err != nil {
		t.Fatal(err)
	}

	provenanceByImage := make(map[string]concurrentImageIdentity, len(detachedIdentities))
	for _, identity := range detachedIdentities {
		provenanceByImage[identity.ImageID] = identity
	}
	for _, identity := range readyIdentities {
		provenance := provenanceByImage[identity.ImageID]
		t.Logf(
			"PASS image=%s task=%s worker=%s log_stream=%s ami=%s snapshots=%s",
			identity.ImageID,
			provenance.TaskID,
			provenance.WorkerInstance,
			provenance.LogStream,
			identity.AMI,
			strings.Join(identity.SnapshotIDs, ","),
		)
	}
	t.Logf("PASS cleanup project=%s: no active worker, AMI, snapshot, or tagged project resource remains", project.ProjectID)
}

func validateConcurrentImagesScenario(planProject plantypes.Project, stateProject state.Project) (concurrentImagesScenario, error) {
	if len(planProject.Images) != 2 {
		return concurrentImagesScenario{}, fmt.Errorf("concurrent-image live row requires exactly two plan images")
	}
	if len(planProject.Services) != 0 || len(planProject.Endpoints) != 0 || len(planProject.Keys) != 0 {
		return concurrentImagesScenario{}, fmt.Errorf("concurrent-image live row must not include services, endpoints, or keys")
	}
	if len(stateProject.Images) != 0 {
		return concurrentImagesScenario{}, fmt.Errorf("concurrent-image live row requires a fresh project with no image state")
	}
	if strings.TrimSpace(planProject.Credentials.DockerHub.Username) == "" {
		return concurrentImagesScenario{}, fmt.Errorf("concurrent-image live row requires a Docker Hub username in the plan")
	}

	images := append([]plantypes.Image(nil), planProject.Images...)
	sort.Slice(images, func(i, j int) bool { return images[i].ID < images[j].ID })
	runtimeDigest := ""
	for _, image := range images {
		if err := validateLiveComponentID(common.ComponentKindImage, image.ID); err != nil {
			return concurrentImagesScenario{}, err
		}
		if image.OnDeploy != common.ActionCreate {
			return concurrentImagesScenario{}, fmt.Errorf("image %s must have on_deploy CREATE", image.ID)
		}
		if image.InstanceType != concurrentImagesInstanceType || image.Resolved == nil || image.Resolved.Architecture != "x86_64" || image.Resolved.Accelerator != plantypes.ImageAcceleratorNVIDIA {
			return concurrentImagesScenario{}, fmt.Errorf("image %s is outside the qualified g5.xlarge/x86_64/NVIDIA row", image.ID)
		}
		if image.Resolved.GPU == nil || image.Resolved.GPU.InstanceType != concurrentImagesInstanceType || image.Resolved.GPU.Count != 1 {
			return concurrentImagesScenario{}, fmt.Errorf("image %s must resolve to exactly one g5.xlarge GPU", image.ID)
		}
		hf := image.Resolved.Model.Source.HuggingFace
		if image.Resolved.Model.Source.Type != common.ModelSourceTypeHuggingFace || hf == nil ||
			hf.RepoID != concurrentImagesQwenRepo || hf.Revision != concurrentImagesQwenRevision {
			return concurrentImagesScenario{}, fmt.Errorf("image %s does not use the approved immutable Qwen fixture", image.ID)
		}
		if hf.PipelineTag != "text-generation" {
			return concurrentImagesScenario{}, fmt.Errorf("image %s does not resolve as text-generation", image.ID)
		}
		runtime := image.Resolved.Runtime
		if runtime.Type != plantypes.RuntimeTypeVLLM || runtime.Tag != concurrentImagesRuntimeTag || !strings.HasPrefix(runtime.Digest, "sha256:") {
			return concurrentImagesScenario{}, fmt.Errorf("image %s does not use digest-pinned vllm@%s", image.ID, concurrentImagesRuntimeTag)
		}
		if runtimeDigest == "" {
			runtimeDigest = runtime.Digest
		} else if runtime.Digest != runtimeDigest {
			return concurrentImagesScenario{}, fmt.Errorf("both images must use the same resolved runtime digest")
		}
	}
	return concurrentImagesScenario{Images: images}, nil
}

func concurrentImageIdentities(project state.Project, images []plantypes.Image, requireReady bool) ([]concurrentImageIdentity, error) {
	observations := make([]concurrentImageIdentity, 0, len(images))
	for _, image := range images {
		observed := observeLiveImage(project, image.ID)
		if !observed.ComponentExists {
			return nil, fmt.Errorf("image %s is missing from live state", image.ID)
		}
		if requireReady {
			if !observed.Succeeded() {
				return nil, fmt.Errorf("image %s did not reach READY (%s)", image.ID, observed.Diagnostic())
			}
		} else if observed.Status != state.ImageStatusBuilding || observed.BuildStatus != common.StagingTaskStatusRunning {
			return nil, fmt.Errorf("image %s was not actively building at detach (%s)", image.ID, observed.Diagnostic())
		}
		observations = append(observations, concurrentImageIdentity{
			ImageID:        image.ID,
			TaskID:         observed.TaskID,
			WorkerInstance: observed.WorkerInstance,
			LogGroup:       observed.LogGroup,
			LogStream:      observed.LogStream,
			AMI:            observed.AMI,
			SnapshotIDs:    append([]string(nil), observed.SnapshotIDs...),
		})
	}
	return observations, nil
}

func validateDistinctConcurrentImageIdentities(identities []concurrentImageIdentity, requireArtifacts bool) error {
	if len(identities) != 2 {
		return fmt.Errorf("expected exactly two image identities")
	}
	seenTasks := map[string]bool{}
	seenWorkers := map[string]bool{}
	seenStreams := map[string]bool{}
	seenAMIs := map[string]bool{}
	for _, identity := range identities {
		if requireArtifacts {
			if identity.AMI == "" || len(identity.SnapshotIDs) == 0 || seenAMIs[identity.AMI] {
				return fmt.Errorf("image %s is missing a distinct AMI or root snapshot", identity.ImageID)
			}
			seenAMIs[identity.AMI] = true
			continue
		}
		if identity.TaskID == "" || identity.WorkerInstance == "" || identity.LogGroup == "" || identity.LogStream == "" {
			return fmt.Errorf("image %s is missing task, worker, or CloudWatch identity", identity.ImageID)
		}
		if seenTasks[identity.TaskID] || seenWorkers[identity.WorkerInstance] || seenStreams[identity.LogStream] {
			return fmt.Errorf("concurrent image tasks, workers, and log streams must be distinct")
		}
		seenTasks[identity.TaskID] = true
		seenWorkers[identity.WorkerInstance] = true
		seenStreams[identity.LogStream] = true
	}
	return nil
}

func requireStableConcurrentImageIdentities(before, after []concurrentImageIdentity) error {
	if len(before) != len(after) {
		return fmt.Errorf("concurrent image identity count changed across resume")
	}
	beforeByImage := make(map[string]concurrentImageIdentity, len(before))
	for _, identity := range before {
		beforeByImage[identity.ImageID] = identity
	}
	for _, identity := range after {
		prior, ok := beforeByImage[identity.ImageID]
		if !ok || prior.TaskID != identity.TaskID || prior.WorkerInstance != identity.WorkerInstance ||
			prior.LogGroup != identity.LogGroup || prior.LogStream != identity.LogStream {
			return fmt.Errorf("image %s changed task, worker, or log identity across resume", identity.ImageID)
		}
	}
	return nil
}

type concurrentImageCloudInventory struct {
	ActiveWorkers []string
	AMIs          []string
	Snapshots     []string
}

func waitForConcurrentImageCloudAbsence(ctx context.Context, runner liveProcessRunner, scope liveInventoryScope, identities []concurrentImageIdentity) error {
	snapshotIDs := make([]string, 0, len(identities))
	for _, identity := range identities {
		snapshotIDs = append(snapshotIDs, identity.SnapshotIDs...)
	}
	if len(snapshotIDs) == 0 {
		return fmt.Errorf("exact snapshot identities are required for cleanup verification")
	}
	ticker := time.NewTicker(15 * time.Second)
	defer ticker.Stop()
	var last concurrentImageCloudInventory
	for {
		inventory, err := queryConcurrentImageCloudInventory(ctx, runner, scope, snapshotIDs)
		if err != nil {
			return err
		}
		last = inventory
		tagged, err := queryLiveProjectTagInventory(ctx, runner, scope)
		if err != nil {
			return err
		}
		liveTagged := 0
		for _, resource := range tagged {
			// Resource Groups Tagging retains deleted EC2 rows for a while.
			// Workers, AMIs, and exact snapshots are checked directly above, so
			// their historical tag rows are not live cleanup failures.
			if concurrentImageTagCoveredByDirectInventory(resource.ARN) {
				continue
			}
			liveTagged++
		}
		if len(last.ActiveWorkers) == 0 && len(last.AMIs) == 0 && len(last.Snapshots) == 0 && liveTagged == 0 {
			return nil
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf(
				"project cloud cleanup did not settle: active_workers=%d amis=%d snapshots=%d",
				len(last.ActiveWorkers), len(last.AMIs), len(last.Snapshots),
			)
		case <-ticker.C:
		}
	}
}

func concurrentImageTagCoveredByDirectInventory(arn string) bool {
	for _, resourceType := range []string{":instance/", ":image/", ":snapshot/"} {
		if strings.Contains(arn, resourceType) {
			return true
		}
	}
	return false
}

func queryConcurrentImageCloudInventory(ctx context.Context, runner liveProcessRunner, scope liveInventoryScope, snapshotIDs []string) (concurrentImageCloudInventory, error) {
	if runner == nil {
		return concurrentImageCloudInventory{}, fmt.Errorf("cloud inventory process runner is required")
	}
	if err := validateLiveComponentID(common.ComponentKindProject, strings.TrimSpace(scope.ProjectID)); err != nil {
		return concurrentImageCloudInventory{}, err
	}
	if err := awsregion.Validate(strings.TrimSpace(scope.Region)); err != nil {
		return concurrentImageCloudInventory{}, err
	}
	if profile := strings.TrimSpace(scope.Profile); profile != "" && !liveAWSProfilePattern.MatchString(profile) {
		return concurrentImageCloudInventory{}, fmt.Errorf("invalid AWS profile for cloud inventory")
	}
	for _, snapshotID := range snapshotIDs {
		if !liveSnapshotIDPattern.MatchString(strings.TrimSpace(snapshotID)) {
			return concurrentImageCloudInventory{}, fmt.Errorf("invalid snapshot ID for cloud inventory")
		}
	}
	base := []string{"--region", scope.Region, "--no-cli-pager"}
	if scope.Profile != "" {
		base = append(base, "--profile", scope.Profile)
	}
	projectFilter := "Name=tag:" + awstags.KeyProjectID + ",Values=" + scope.ProjectID

	instances, err := runConcurrentImageAWSJSON(ctx, runner, append([]string{
		"ec2", "describe-instances", "--filters", projectFilter,
		"Name=instance-state-name,Values=pending,running,shutting-down,stopping,stopped",
		"--output", "json",
	}, base...))
	if err != nil {
		return concurrentImageCloudInventory{}, err
	}
	images, err := runConcurrentImageAWSJSON(ctx, runner, append([]string{
		"ec2", "describe-images", "--owners", "self", "--filters", projectFilter, "--output", "json",
	}, base...))
	if err != nil {
		return concurrentImageCloudInventory{}, err
	}
	snapshots, err := runConcurrentImageAWSJSON(ctx, runner, append([]string{
		"ec2", "describe-snapshots", "--owner-ids", "self", "--filters",
		"Name=snapshot-id,Values=" + strings.Join(snapshotIDs, ","), "--output", "json",
	}, base...))
	if err != nil {
		return concurrentImageCloudInventory{}, err
	}

	var instanceDoc struct {
		Reservations []struct {
			Instances []struct {
				ID string `json:"InstanceId"`
			} `json:"Instances"`
		} `json:"Reservations"`
	}
	var imageDoc struct {
		Images []struct {
			ID string `json:"ImageId"`
		} `json:"Images"`
	}
	var snapshotDoc struct {
		Snapshots []struct {
			ID string `json:"SnapshotId"`
		} `json:"Snapshots"`
	}
	if err := json.Unmarshal(instances, &instanceDoc); err != nil {
		return concurrentImageCloudInventory{}, fmt.Errorf("decode project instance inventory")
	}
	if err := json.Unmarshal(images, &imageDoc); err != nil {
		return concurrentImageCloudInventory{}, fmt.Errorf("decode project AMI inventory")
	}
	if err := json.Unmarshal(snapshots, &snapshotDoc); err != nil {
		return concurrentImageCloudInventory{}, fmt.Errorf("decode project snapshot inventory")
	}
	result := concurrentImageCloudInventory{}
	for _, reservation := range instanceDoc.Reservations {
		for _, instance := range reservation.Instances {
			result.ActiveWorkers = append(result.ActiveWorkers, instance.ID)
		}
	}
	for _, image := range imageDoc.Images {
		result.AMIs = append(result.AMIs, image.ID)
	}
	for _, snapshot := range snapshotDoc.Snapshots {
		result.Snapshots = append(result.Snapshots, snapshot.ID)
	}
	sort.Strings(result.ActiveWorkers)
	sort.Strings(result.AMIs)
	sort.Strings(result.Snapshots)
	return result, nil
}

func runConcurrentImageAWSJSON(ctx context.Context, runner liveProcessRunner, args []string) ([]byte, error) {
	output, err := runner.Run(ctx, "aws", args...)
	if err != nil {
		return nil, fmt.Errorf("query concurrent-image cloud inventory: %w", err)
	}
	if len(output) > maxLiveInventoryOutputBytes {
		return nil, fmt.Errorf("concurrent-image cloud inventory exceeded output limit")
	}
	return output, nil
}
