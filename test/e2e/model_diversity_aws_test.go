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
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"lvx-deploy/internal/defaults"
	"lvx-deploy/internal/repository"
	"lvx-deploy/internal/types/common"
	plantypes "lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

const (
	modelDiversityRepo                 = "TinyLlama/TinyLlama-1.1B-Chat-v1.0"
	modelDiversityRevision             = "fe8a4ea1ffedaf415f4da2f062534de366a451e6"
	modelDiversityRuntimeDigest        = "sha256:befccf0e7e4089aa23926bb6f887a85c0d46c2a99e6de5c5ffdf5cb7957c5b34"
	modelDiversityParameterCount int64 = 1100048384
	modelDiversityWeightBytes    int64 = 2200096768
	modelDiversityPathPrefix           = "/tinyllama"
)

type modelDiversityScenario struct {
	Image    plantypes.Image
	Service  plantypes.Service
	Endpoint plantypes.Endpoint
	Key      plantypes.Key
}

type modelDiversityLogEvent struct {
	Message       string `json:"message"`
	LogStreamName string `json:"logStreamName"`
}

type modelDiversityLogReview struct {
	EventCount       int
	StreamNames      []string
	DockerEvents     int
	PyTorchCUDAPass  bool
	VLLMCUDAPass     bool
	InferenceHealthy bool
	ArchitectureSeen bool
	FatalCategories  []string
}

func (review modelDiversityLogReview) complete() bool {
	return review.EventCount > 0 && review.DockerEvents > 0 && review.PyTorchCUDAPass &&
		review.VLLMCUDAPass && review.InferenceHealthy && len(review.FatalCategories) == 0
}

// TestModelDiversityAWS owns the Phase 4.2 public-model diversity row. It
// requires a fresh disposable project containing exactly one approved
// TinyLlama image and owns the supported image -> edge -> service deployment
// sequence. Ordinary test runs skip it.
func TestModelDiversityAWS(t *testing.T) {
	skipUnlessLiveAWS(t)
	requireLiveAWSScenario(t, EnvE2EAWSRunModelDiversity)

	h := NewAWSTestHelper(t)
	project := requireAWSProject(t)
	repo := repository.NewWithPaths(
		filepath.Join(project.Dir, defaults.PlanFileName),
		filepath.Join(project.Dir, defaults.StateFileName),
	)
	planProject, err := repo.ReadPlan()
	if err != nil {
		t.Fatal("read model-diversity plan")
	}
	stateProject, err := repo.ReadState()
	if err != nil {
		t.Fatal("read model-diversity state")
	}
	image, err := validateModelDiversityImageScenario(planProject, stateProject)
	if err != nil {
		t.Fatal(err)
	}

	sourceRoot, err := livePreflightSourceRoot()
	if err != nil {
		t.Fatal("resolve source checkout for model-diversity preflight")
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
	if err := recorder.Record(common.ComponentKindImage, image.ID); err != nil {
		t.Fatal(err)
	}
	disarmFailureCleanup := registerModelDiversityFailureCleanup(t, h, repo, project)

	deployCtx, deployCancel := context.WithTimeout(context.Background(), 120*time.Minute)
	deployed := h.RunLiveContextAttached(deployCtx, "deploy", "--yes", "--wait-services")
	deployCancel()
	deployed.Output = redactLiveAPIKeys(deployed.Output)
	if deployed.ExitCode != 0 {
		t.Fatalf("model-diversity deploy exited with code %d:\n%s", deployed.ExitCode, deployed.Output)
	}

	settled, err := repo.ReadState()
	if err != nil {
		t.Fatal("read settled model-diversity state")
	}
	imageIdentities, err := concurrentImageIdentities(settled, []plantypes.Image{image}, true)
	if err != nil {
		t.Fatal(err)
	}
	imageIdentity := imageIdentities[0]
	if imageIdentity.AMI == "" || len(imageIdentity.SnapshotIDs) == 0 {
		t.Fatal("model-diversity image is missing its AMI or root snapshot")
	}

	edgeAdd := h.RunLive("network", "edge", "add", "--nat-mode", "single")
	if edgeAdd.ExitCode != 0 {
		t.Fatalf("model-diversity edge add exited with code %d:\n%s", edgeAdd.ExitCode, redactLiveAPIKeys(edgeAdd.Output))
	}
	edgeCtx, edgeCancel := context.WithTimeout(context.Background(), 45*time.Minute)
	edgeDeploy := h.RunLiveContextAttached(edgeCtx, "deploy", "--yes", "--wait-services")
	edgeCancel()
	edgeDeploy.Output = redactLiveAPIKeys(edgeDeploy.Output)
	if edgeDeploy.ExitCode != 0 {
		t.Fatalf("model-diversity edge deploy exited with code %d:\n%s", edgeDeploy.ExitCode, edgeDeploy.Output)
	}

	serviceAdd := h.RunLive(
		"service", "add", image.ID,
		"--name", "tinyllama", "--instance-type", concurrentImagesInstanceType,
		"--min-instances", "1", "--max-instances", "1", "--yes",
	)
	if serviceAdd.ExitCode != 0 {
		t.Fatalf("model-diversity service add exited with code %d:\n%s", serviceAdd.ExitCode, redactLiveAPIKeys(serviceAdd.Output))
	}
	serviceID := h.ExtractIDWithPrefix(serviceAdd.Output, "srv")
	if serviceID == "" {
		t.Fatal("model-diversity service add did not return a service ID")
	}
	endpointAdd := h.RunLive(
		"endpoint", "add", serviceID,
		"--name", "tinyllama", "--path-prefix", modelDiversityPathPrefix,
		"--with-key=tinyllama-key", "--rate-limit", "60", "--yes",
	)
	if endpointAdd.ExitCode != 0 {
		t.Fatalf("model-diversity endpoint/key add exited with code %d:\n%s", endpointAdd.ExitCode, redactLiveAPIKeys(endpointAdd.Output))
	}

	servicePlan, err := repo.ReadPlan()
	if err != nil {
		t.Fatal("read model-diversity service plan")
	}
	serviceState, err := repo.ReadState()
	if err != nil {
		t.Fatal("read model-diversity service state")
	}
	scenario, err := validateModelDiversityServiceScenario(servicePlan, serviceState, image.ID)
	if err != nil {
		t.Fatal(err)
	}
	for kind, id := range map[common.ComponentKind]string{
		common.ComponentKindService:  scenario.Service.ID,
		common.ComponentKindEndpoint: scenario.Endpoint.ID,
		common.ComponentKindKey:      scenario.Key.ID,
	} {
		if err := recorder.Record(kind, id); err != nil {
			t.Fatal(err)
		}
	}

	servicePreflightCtx, servicePreflightCancel := context.WithTimeout(context.Background(), 3*time.Minute)
	_, err = runLiveScenarioPreflight(servicePreflightCtx, preflightConfig, liveScenarioPreflightDeps{
		Process:      execLiveProcessRunner{},
		RunCandidate: liveCandidatePreflightRunner(h),
	})
	servicePreflightCancel()
	if err != nil {
		t.Fatal(err)
	}

	deployStarted := time.Now().UTC()
	serviceDeployCtx, serviceDeployCancel := context.WithTimeout(context.Background(), 60*time.Minute)
	serviceDeploy := h.RunLiveContextAttached(serviceDeployCtx, "deploy", "--yes", "--wait-services")
	serviceDeployCancel()
	serviceDeploy.Output = redactLiveAPIKeys(serviceDeploy.Output)
	if serviceDeploy.ExitCode != 0 {
		t.Fatalf("model-diversity service deploy exited with code %d:\n%s", serviceDeploy.ExitCode, serviceDeploy.Output)
	}

	settled, err = repo.ReadState()
	if err != nil {
		t.Fatal("read settled model-diversity service state")
	}
	serviceScenario := concurrentServicesScenario{
		Image:     image,
		Services:  []plantypes.Service{scenario.Service},
		Endpoints: map[string]plantypes.Endpoint{scenario.Service.ID: scenario.Endpoint},
		Keys:      map[string]plantypes.Key{scenario.Endpoint.ID: scenario.Key},
	}
	serviceIdentities, err := concurrentServiceIdentities(settled, serviceScenario, true)
	if err != nil {
		t.Fatal(err)
	}
	scope := liveInventoryScope{ProjectID: project.ProjectID, Region: project.Region, Profile: project.Profile}
	instanceCtx, instanceCancel := context.WithTimeout(context.Background(), 5*time.Minute)
	serviceIdentities, err = waitForConcurrentServiceInstances(instanceCtx, execLiveProcessRunner{}, scope, serviceIdentities)
	instanceCancel()
	if err != nil {
		t.Fatal(err)
	}
	serviceIdentity := serviceIdentities[0]
	if len(serviceIdentity.InstanceIDs) != 1 {
		t.Fatalf("service %s has %d instances, want one", scenario.Service.ID, len(serviceIdentity.InstanceIDs))
	}

	tokenCtx, tokenCancel := context.WithTimeout(context.Background(), time.Minute)
	token, err := readLiveKeySecret(tokenCtx, execLiveProcessRunner{}, scope, serviceIdentity.KeyID, serviceIdentity.KeySecretARN)
	tokenCancel()
	if err != nil {
		t.Fatal(err)
	}
	apiCtx, apiCancel := context.WithTimeout(context.Background(), 5*time.Minute)
	modelID, modelsObservation, chatObservation, err := assertConcurrentServiceAPI(
		apiCtx,
		&http.Client{Timeout: 2 * time.Minute},
		serviceIdentity.EndpointURL,
		token,
	)
	apiCancel()
	token = ""
	if err != nil {
		t.Fatal(err)
	}
	if modelID == "" || modelsObservation.StatusCode != http.StatusOK || chatObservation.StatusCode != http.StatusOK {
		t.Fatal("model-diversity API assertions returned incomplete sanitized evidence")
	}

	logCtx, logCancel := context.WithTimeout(context.Background(), 8*time.Minute)
	logReview, err := waitForModelDiversityStartupLogReview(
		logCtx,
		execLiveProcessRunner{},
		scope,
		scenario.Service.ID,
		serviceIdentity.LogGroupName,
		deployStarted.Add(-time.Minute),
	)
	logCancel()
	if err != nil {
		t.Fatal(err)
	}

	settledPlan := h.RunLive("plan")
	if settledPlan.ExitCode != 0 || !strings.Contains(settledPlan.Output, "Result: NO CHANGES (0 operations)") {
		t.Fatalf("settled model-diversity plan was not a no-op:\n%s", redactLiveAPIKeys(settledPlan.Output))
	}
	settledDeploy := h.RunLive("deploy", "--yes", "--wait-services")
	settledDeploy.Output = redactLiveAPIKeys(settledDeploy.Output)
	if settledDeploy.ExitCode != 0 || !strings.Contains(settledDeploy.Output, "Result: NO CHANGES (0 operations)") {
		t.Fatalf("settled model-diversity deploy was not a no-op:\n%s", settledDeploy.Output)
	}

	deletePlan := h.RunLive("project", "delete", "--cascade", "--yes")
	if deletePlan.ExitCode != 0 {
		t.Fatalf("model-diversity cascade planning exited with code %d:\n%s", deletePlan.ExitCode, redactLiveAPIKeys(deletePlan.Output))
	}
	teardownCtx, teardownCancel := context.WithTimeout(context.Background(), 75*time.Minute)
	teardown := h.RunLiveContextAttached(teardownCtx, "deploy", "--yes", "--keep-local-files", "--wait-services")
	teardownCancel()
	teardown.Output = redactLiveAPIKeys(teardown.Output)
	if teardown.ExitCode != 0 {
		t.Fatalf("model-diversity teardown exited with code %d:\n%s", teardown.ExitCode, teardown.Output)
	}
	disarmFailureCleanup()

	audit := h.RunLive("project", "audit")
	if audit.ExitCode != 0 || !strings.Contains(audit.Output, "No orphaned resources found") {
		t.Fatalf("post-teardown audit was not clean:\n%s", redactLiveAPIKeys(audit.Output))
	}
	cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 12*time.Minute)
	err = waitForModelDiversityCloudAbsence(cleanupCtx, execLiveProcessRunner{}, scope, imageIdentity, serviceIdentity)
	cleanupCancel()
	if err != nil {
		t.Fatal(err)
	}

	t.Logf(
		"PASS model=%s revision=%s runtime=%s digest=%s image=%s ami=%s snapshots=%s",
		modelDiversityRepo,
		modelDiversityRevision,
		concurrentImagesRuntimeTag,
		modelDiversityRuntimeDigest,
		image.ID,
		imageIdentity.AMI,
		strings.Join(imageIdentity.SnapshotIDs, ","),
	)
	t.Logf(
		"PASS service=%s instance=%s endpoint=%s key=%s models=200 chat=200 startup_events=%d streams=%s architecture_seen=%t",
		scenario.Service.ID,
		strings.Join(serviceIdentity.InstanceIDs, ","),
		serviceIdentity.EndpointID,
		serviceIdentity.KeyID,
		logReview.EventCount,
		strings.Join(logReview.StreamNames, ","),
		logReview.ArchitectureSeen,
	)
	t.Logf("PASS cleanup project=%s: direct image, service, network, and tagged inventories are empty", project.ProjectID)
}

func validateModelDiversityImageScenario(planProject plantypes.Project, stateProject state.Project) (plantypes.Image, error) {
	if len(planProject.Models) != 0 {
		return plantypes.Image{}, fmt.Errorf("model-diversity row uses the primary image path with no standalone model component")
	}
	if len(planProject.Images) != 1 || len(planProject.Services) != 0 ||
		len(planProject.Endpoints) != 0 || len(planProject.Keys) != 0 {
		return plantypes.Image{}, fmt.Errorf("model-diversity image stage requires exactly one image and no service/endpoint/key intent")
	}
	if len(stateProject.Models) != 0 || len(stateProject.Images) != 0 || len(stateProject.Services) != 0 ||
		len(stateProject.Endpoints) != 0 || len(stateProject.Keys) != 0 {
		return plantypes.Image{}, fmt.Errorf("model-diversity image stage requires fresh component state")
	}
	if !planProject.Network.FoundationDesired() || planProject.Network.Foundation.OnDeploy != common.ActionCreate ||
		planProject.Network.Edge.Enabled || planProject.Network.Edge.OnDeploy != "" {
		return plantypes.Image{}, fmt.Errorf("model-diversity image stage requires fresh foundation CREATE intent with edge disabled")
	}
	if strings.TrimSpace(planProject.Credentials.DockerHub.Username) == "" {
		return plantypes.Image{}, fmt.Errorf("model-diversity image build requires a planned Docker Hub username")
	}

	image := planProject.Images[0]
	if err := validateLiveComponentID(common.ComponentKindImage, image.ID); err != nil {
		return plantypes.Image{}, err
	}
	if image.OnDeploy != common.ActionCreate {
		return plantypes.Image{}, fmt.Errorf("image %s must have on_deploy CREATE", image.ID)
	}
	if err := validateModelDiversityImageConfig(image); err != nil {
		return plantypes.Image{}, err
	}
	return image, nil
}

func validateModelDiversityServiceScenario(planProject plantypes.Project, stateProject state.Project, expectedImageID string) (modelDiversityScenario, error) {
	if len(planProject.Models) != 1 || len(planProject.Images) != 1 || len(planProject.Services) != 1 ||
		len(planProject.Endpoints) != 1 || len(planProject.Keys) != 1 {
		return modelDiversityScenario{}, fmt.Errorf(
			"model-diversity service stage requires one materialized model and one image/service/endpoint/key graph; got models=%d images=%d services=%d endpoints=%d keys=%d",
			len(planProject.Models), len(planProject.Images), len(planProject.Services), len(planProject.Endpoints), len(planProject.Keys),
		)
	}
	if len(stateProject.Models) != 1 || len(stateProject.Images) != 1 || len(stateProject.Services) != 0 ||
		len(stateProject.Endpoints) != 0 || len(stateProject.Keys) != 0 ||
		stateProject.Images[0].ID != expectedImageID || stateProject.Images[0].Status != state.ImageStatusReady {
		return modelDiversityScenario{}, fmt.Errorf(
			"model-diversity service stage requires only the materialized model and approved READY image in component state; got models=%d images=%d services=%d endpoints=%d keys=%d",
			len(stateProject.Models), len(stateProject.Images), len(stateProject.Services), len(stateProject.Endpoints), len(stateProject.Keys),
		)
	}
	if !planProject.Network.FoundationDesired() || !planProject.Network.Edge.Enabled ||
		stateProject.Network.Status != state.NetworkStatusReady || !stateProject.Network.EdgeDeployed() {
		return modelDiversityScenario{}, fmt.Errorf("model-diversity service stage requires a settled READY network edge")
	}

	image := planProject.Images[0]
	if image.ID != expectedImageID || image.OnDeploy != "" {
		return modelDiversityScenario{}, fmt.Errorf("model-diversity service stage image does not match the settled image")
	}
	if err := validateModelDiversityImageConfig(image); err != nil {
		return modelDiversityScenario{}, err
	}
	materializedModel := planProject.Models[0]
	if materializedModel.ID != image.ModelID || materializedModel.OnDeploy != "" ||
		materializedModel.Ref != modelDiversityRepo+":"+modelDiversityRevision || materializedModel.Resolved == nil {
		return modelDiversityScenario{}, fmt.Errorf("model-diversity service stage materialized model does not match the image-owned model")
	}
	if err := validateModelDiversitySource(materializedModel.Resolved.Source); err != nil {
		return modelDiversityScenario{}, err
	}
	stateModel := stateProject.Models[0]
	stateHF := stateModel.Source.HuggingFace
	if stateModel.ID != image.ModelID || stateModel.Status != state.ModelStatusReady ||
		stateModel.Source.Type != common.ModelSourceTypeHuggingFace || stateHF == nil ||
		stateHF.RepoID != modelDiversityRepo || stateHF.Revision != modelDiversityRevision {
		return modelDiversityScenario{}, fmt.Errorf("model-diversity service stage state model is not the READY image-owned model")
	}
	service := planProject.Services[0]
	endpoint := planProject.Endpoints[0]
	key := planProject.Keys[0]
	for kind, component := range map[common.ComponentKind]plantypes.Component{
		common.ComponentKindService:  service.Component,
		common.ComponentKindEndpoint: endpoint.Component,
		common.ComponentKindKey:      key.Component,
	} {
		if err := validateLiveComponentID(kind, component.ID); err != nil {
			return modelDiversityScenario{}, err
		}
		if component.OnDeploy != common.ActionCreate {
			return modelDiversityScenario{}, fmt.Errorf("%s %s must have on_deploy CREATE", kind, component.ID)
		}
	}

	if service.ImageID != image.ID || service.InstanceType != concurrentImagesInstanceType || service.Architecture != "x86_64" ||
		service.Accelerator != plantypes.ImageAcceleratorNVIDIA || service.GPU == nil || service.GPU.Count != 1 ||
		service.GPU.InstanceType != concurrentImagesInstanceType || service.TensorParallelSize != 1 ||
		service.Scaling.MinInstances != 1 || service.Scaling.MaxInstances != 1 {
		return modelDiversityScenario{}, fmt.Errorf("model-diversity service is outside the approved one-A10G 1/1 shape")
	}
	if endpoint.ServiceID != service.ID || !endpoint.RequiresAuth() || endpoint.Hostname != "" || endpoint.PathPrefix != modelDiversityPathPrefix {
		return modelDiversityScenario{}, fmt.Errorf("model-diversity endpoint must be the authenticated HTTP %s route", modelDiversityPathPrefix)
	}
	if key.EndpointID != endpoint.ID {
		return modelDiversityScenario{}, fmt.Errorf("model-diversity key must belong to the approved endpoint")
	}
	return modelDiversityScenario{Image: image, Service: service, Endpoint: endpoint, Key: key}, nil
}

func validateModelDiversityImageConfig(image plantypes.Image) error {
	if err := validateLiveComponentID(common.ComponentKindModel, image.ModelID); err != nil {
		return err
	}
	if image.Resolved == nil || image.Resolved.Model.Ref != modelDiversityRepo+":"+modelDiversityRevision ||
		image.InstanceType != concurrentImagesInstanceType ||
		image.Resolved.Architecture != "x86_64" || image.Resolved.Accelerator != plantypes.ImageAcceleratorNVIDIA ||
		image.Resolved.GPU == nil || image.Resolved.GPU.InstanceType != concurrentImagesInstanceType || image.Resolved.GPU.Count != 1 {
		return fmt.Errorf("model-diversity image is outside the approved x86_64 one-A10G shape")
	}
	if err := validateModelDiversitySource(image.Resolved.Model.Source); err != nil {
		return err
	}
	runtime := image.Resolved.Runtime
	if runtime.Type != plantypes.RuntimeTypeVLLM || runtime.Tag != concurrentImagesRuntimeTag || runtime.Digest != modelDiversityRuntimeDigest {
		return fmt.Errorf("model-diversity image must use the qualified digest-pinned vllm@%s", concurrentImagesRuntimeTag)
	}
	return nil
}

func validateModelDiversitySource(source common.ModelSource) error {
	hf := source.HuggingFace
	if source.Type != common.ModelSourceTypeHuggingFace || hf == nil || hf.RepoID != modelDiversityRepo ||
		hf.Revision != modelDiversityRevision || hf.PipelineTag != "text-generation" || hf.LibraryName != "transformers" ||
		hf.SafetensorsParameterTotal != modelDiversityParameterCount || hf.SafetensorsParametersByDtype["BF16"] != modelDiversityParameterCount ||
		hf.EstimatedWeightBytes != modelDiversityWeightBytes {
		return fmt.Errorf("model-diversity source does not match the frozen TinyLlama metadata")
	}
	return nil
}

func registerModelDiversityFailureCleanup(t *testing.T, h *TestHelper, repo *repository.ProjectRepository, project liveAWSProject) func() {
	t.Helper()
	return registerLiveFailureCleanup(t, liveFailureCleanup{
		Target:  liveCleanupTarget{ProjectID: project.ProjectID, Kind: common.ComponentKindProject, ComponentID: project.ProjectID},
		Timeout: 90 * time.Minute,
		Action:  modelDiversityCleanupAction(h, repo),
	})
}

// modelDiversityCleanupAction can be reused by scenarios that own a whole
// disposable project; it never acts on an unacknowledged external project.
func modelDiversityCleanupAction(h *TestHelper, repo *repository.ProjectRepository) liveCleanupAction {
	return func(ctx context.Context, target liveCleanupTarget) error {
		if err := target.validate(); err != nil {
			return err
		}
		project, err := repo.ReadPlan()
		if err != nil || project.ID != target.ProjectID || target.Kind != common.ComponentKindProject {
			return fmt.Errorf("failure cleanup project identity does not match the acknowledged project")
		}
		latest, readErr := repo.ReadState()
		if readErr != nil || state.HasActiveImageBuildWorkers(latest.Images) ||
			(latest.Provider.AWS != nil && latest.Provider.AWS.TempEC2Workers.HasActiveStagingWorkers()) {
			var cancelled *CmdResult
			for attempt := 0; attempt < 4; attempt++ {
				cancelled = h.RunLiveContext(ctx, "staging", "cancel", "--all", "--yes")
				if cancelled.ExitCode == 0 || strings.Contains(cancelled.Output, "No in-progress") {
					break
				}
				if !strings.Contains(cancelled.Output, "DependencyViolation") {
					return fmt.Errorf("failure cleanup cancellation exited with code %d", cancelled.ExitCode)
				}
				select {
				case <-ctx.Done():
					return ctx.Err()
				case <-time.After(15 * time.Second):
				}
			}
			if cancelled == nil || (cancelled.ExitCode != 0 && !strings.Contains(cancelled.Output, "No in-progress")) {
				return fmt.Errorf("failure cleanup cancellation did not settle")
			}
		}
		latest, _ = repo.ReadState()
		for _, service := range latest.Services {
			if service.Status == state.ServiceStatusDeploying {
				_ = h.RunLiveContextAttached(ctx, "deploy", "--yes", "--wait-services")
				break
			}
		}
		var planned *CmdResult
		for attempt := 0; attempt < 6; attempt++ {
			planned = h.RunLiveContext(ctx, "project", "delete", "--cascade", "--yes")
			if planned.ExitCode == 0 {
				break
			}
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(10 * time.Second):
			}
		}
		if planned == nil || planned.ExitCode != 0 {
			return fmt.Errorf("failure cleanup cascade planning did not settle")
		}
		result := h.RunLiveContextAttached(ctx, "deploy", "--yes", "--keep-local-files", "--wait-services")
		if result.ExitCode != 0 {
			writeWorkloadCommandDiagnostic("cleanup-deploy-output.txt", result.Output)
			return fmt.Errorf("failure cleanup deploy exited with code %d", result.ExitCode)
		}
		return nil
	}
}

func waitForModelDiversityStartupLogReview(ctx context.Context, runner liveProcessRunner, scope liveInventoryScope, serviceID, logGroup string, since time.Time) (modelDiversityLogReview, error) {
	ticker := time.NewTicker(10 * time.Second)
	defer ticker.Stop()
	var last modelDiversityLogReview
	for {
		review, err := queryModelDiversityStartupLogs(ctx, runner, scope, serviceID, logGroup, since)
		if err != nil {
			return last, err
		}
		last = review
		if len(review.FatalCategories) > 0 {
			return review, fmt.Errorf("startup log review found fatal categories: %s", strings.Join(review.FatalCategories, ", "))
		}
		if review.complete() {
			return review, nil
		}
		select {
		case <-ctx.Done():
			return last, fmt.Errorf("startup log review did not become complete before deadline: events=%d docker_events=%d pytorch_cuda=%t vllm_cuda=%t healthy=%t",
				last.EventCount, last.DockerEvents, last.PyTorchCUDAPass, last.VLLMCUDAPass, last.InferenceHealthy)
		case <-ticker.C:
		}
	}
}

func queryModelDiversityStartupLogs(ctx context.Context, runner liveProcessRunner, scope liveInventoryScope, serviceID, logGroup string, since time.Time) (modelDiversityLogReview, error) {
	base, err := liveAWSInventoryBaseArgs(scope)
	if err != nil {
		return modelDiversityLogReview{}, err
	}
	if runner == nil || serviceID == "" || logGroup != defaults.CloudWatchServiceLogGroup(scope.ProjectID, serviceID) {
		return modelDiversityLogReview{}, fmt.Errorf("exact model-diversity service log identity is required")
	}
	args := []string{
		"logs", "filter-log-events", "--log-group-name", logGroup,
		"--start-time", strconv.FormatInt(since.UnixMilli(), 10),
		"--max-items", "5000", "--output", "json",
	}
	args = append(args, base...)
	output, err := runner.Run(ctx, "aws", args...)
	if err != nil {
		return modelDiversityLogReview{}, fmt.Errorf("query model-diversity startup logs: %w", err)
	}
	if len(output) > maxLiveInventoryOutputBytes {
		return modelDiversityLogReview{}, fmt.Errorf("model-diversity startup logs exceeded bounded output")
	}
	var document struct {
		Events    []modelDiversityLogEvent `json:"events"`
		NextToken string                   `json:"nextToken"`
	}
	if err := json.Unmarshal(output, &document); err != nil {
		return modelDiversityLogReview{}, fmt.Errorf("decode model-diversity startup logs")
	}
	if document.NextToken != "" {
		return modelDiversityLogReview{}, fmt.Errorf("model-diversity startup log review exceeded 5000 events")
	}
	return reviewModelDiversityStartupLogEvents(document.Events), nil
}

func reviewModelDiversityStartupLogEvents(events []modelDiversityLogEvent) modelDiversityLogReview {
	review := modelDiversityLogReview{EventCount: len(events)}
	streams := map[string]bool{}
	fatal := map[string]bool{}
	for _, event := range events {
		streams[event.LogStreamName] = true
		if strings.HasSuffix(event.LogStreamName, "-docker") {
			review.DockerEvents++
		}
		lower := strings.ToLower(event.Message)
		review.PyTorchCUDAPass = review.PyTorchCUDAPass || strings.Contains(lower, "lvx service boot: pytorch cuda preflight passed")
		review.VLLMCUDAPass = review.VLLMCUDAPass || strings.Contains(lower, "lvx service boot: vllm cuda cli preflight passed")
		review.InferenceHealthy = review.InferenceHealthy || strings.Contains(lower, "lvx service boot: inference healthy with zero docker restarts")
		review.ArchitectureSeen = review.ArchitectureSeen || strings.Contains(lower, "llamaforcausallm")
		switch {
		case strings.Contains(lower, "lvx service boot failed:"):
			fatal["service boot failure"] = true
		case strings.Contains(lower, "traceback (most recent call last)"):
			fatal["python traceback"] = true
		case strings.Contains(lower, "runtimeerror:"):
			fatal["runtime error"] = true
		case strings.Contains(lower, "cuda error"), strings.Contains(lower, "no cuda gpus are available"):
			fatal["CUDA error"] = true
		case strings.Contains(lower, "failed to load model"), strings.Contains(lower, "model loader") && strings.Contains(lower, "failed"):
			fatal["model loader failure"] = true
		case strings.Contains(lower, "device initialization failed"), strings.Contains(lower, "engine core initialization failed"):
			fatal["device or engine initialization failure"] = true
		}
	}
	for stream := range streams {
		review.StreamNames = append(review.StreamNames, stream)
	}
	for category := range fatal {
		review.FatalCategories = append(review.FatalCategories, category)
	}
	sort.Strings(review.StreamNames)
	sort.Strings(review.FatalCategories)
	return review
}

type modelDiversityCloudInventory struct {
	ASGs          int
	ASGInstances  int
	ActiveProject int
	TargetGroups  int
	AMIs          int
	Snapshots     int
	NATGateways   int
	Tagged        int
}

func (inventory modelDiversityCloudInventory) empty() bool {
	return inventory.ASGs == 0 && inventory.ASGInstances == 0 && inventory.ActiveProject == 0 &&
		inventory.TargetGroups == 0 && inventory.AMIs == 0 && inventory.Snapshots == 0 &&
		inventory.NATGateways == 0 && inventory.Tagged == 0
}

func (inventory modelDiversityCloudInventory) err() error {
	return fmt.Errorf("model-diversity cleanup remained non-empty: asgs=%d asg_instances=%d active_project_instances=%d target_groups=%d amis=%d snapshots=%d nat_gateways=%d tagged=%d",
		inventory.ASGs, inventory.ASGInstances, inventory.ActiveProject, inventory.TargetGroups,
		inventory.AMIs, inventory.Snapshots, inventory.NATGateways, inventory.Tagged)
}

func waitForModelDiversityCloudAbsence(ctx context.Context, runner liveProcessRunner, scope liveInventoryScope, image concurrentImageIdentity, service concurrentServiceIdentity) error {
	ticker := time.NewTicker(15 * time.Second)
	defer ticker.Stop()
	for {
		inventory, err := queryModelDiversityCloudInventory(ctx, runner, scope, image, service)
		if err != nil {
			if errors.Is(ctx.Err(), context.DeadlineExceeded) {
				return finalModelDiversityCloudAbsenceProbe(runner, scope, image, service)
			}
			return err
		}
		if inventory.empty() {
			return nil
		}
		select {
		case <-ctx.Done():
			if errors.Is(ctx.Err(), context.DeadlineExceeded) {
				return finalModelDiversityCloudAbsenceProbe(runner, scope, image, service)
			}
			return ctx.Err()
		case <-ticker.C:
		}
	}
}

func finalModelDiversityCloudAbsenceProbe(runner liveProcessRunner, scope liveInventoryScope, image concurrentImageIdentity, service concurrentServiceIdentity) error {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	inventory, err := queryModelDiversityCloudInventory(ctx, runner, scope, image, service)
	if err != nil {
		return fmt.Errorf("final model-diversity cleanup inventory: %w", err)
	}
	if inventory.empty() {
		return nil
	}
	return inventory.err()
}

func queryModelDiversityCloudInventory(ctx context.Context, runner liveProcessRunner, scope liveInventoryScope, image concurrentImageIdentity, service concurrentServiceIdentity) (modelDiversityCloudInventory, error) {
	if image.AMI == "" || len(image.SnapshotIDs) == 0 || service.ASGName == "" || service.TargetGroupARN == "" {
		return modelDiversityCloudInventory{}, fmt.Errorf("exact image and service identities are required for cleanup inventory")
	}
	services := []concurrentServiceIdentity{service}
	asgs, err := queryConcurrentServiceASGInstances(ctx, runner, scope, services)
	if err != nil {
		return modelDiversityCloudInventory{}, err
	}
	inventory := modelDiversityCloudInventory{}
	if ids, exists := asgs[service.ASGName]; exists {
		inventory.ASGs = 1
		inventory.ASGInstances = len(ids)
	}
	inventory.TargetGroups, err = queryConcurrentServiceTargetGroups(ctx, runner, scope, services)
	if err != nil {
		return modelDiversityCloudInventory{}, err
	}
	imageInventory, err := queryConcurrentImageCloudInventory(ctx, runner, scope, image.SnapshotIDs)
	if err != nil {
		return modelDiversityCloudInventory{}, err
	}
	inventory.ActiveProject = len(imageInventory.ActiveWorkers)
	inventory.AMIs = len(imageInventory.AMIs)
	inventory.Snapshots = len(imageInventory.Snapshots)
	inventory.NATGateways, err = queryConcurrentServiceProjectNATGateways(ctx, runner, scope)
	if err != nil {
		return modelDiversityCloudInventory{}, err
	}
	tagged, err := queryLiveProjectTagInventory(ctx, runner, scope)
	if err != nil {
		return modelDiversityCloudInventory{}, err
	}
	for _, resource := range tagged {
		if !concurrentImageTagCoveredByDirectInventory(resource.ARN) && !concurrentServiceTagCoveredByDirectInventory(resource.ARN) {
			inventory.Tagged++
		}
	}
	return inventory, nil
}
