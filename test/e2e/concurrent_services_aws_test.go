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
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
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
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
	plantypes "lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

var (
	liveAPIKeyPattern   = regexp.MustCompile(`lvx_[A-Za-z0-9_-]{20,}`)
	liveASGNamePattern  = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9-]{0,254}$`)
	liveInstancePattern = regexp.MustCompile(`^i-[0-9a-f]{8,17}$`)
)

type concurrentServicesScenario struct {
	Image     plantypes.Image
	Services  []plantypes.Service
	Endpoints map[string]plantypes.Endpoint
	Keys      map[string]plantypes.Key
}

type concurrentServiceIdentity struct {
	ServiceID      string
	ASGName        string
	TargetGroupARN string
	InstanceIDs    []string
	LogGroupName   string
	EndpointID     string
	EndpointURL    string
	KeyID          string
	KeySecretARN   string
}

// TestConcurrentServicesAWS owns the Phase 3.3 live row. The disposable
// project must already contain one qualified READY image, a READY network edge,
// and exactly two pending service/endpoint/key branches. Ordinary test runs
// skip the row.
func TestConcurrentServicesAWS(t *testing.T) {
	skipUnlessLiveAWS(t)
	requireLiveAWSScenario(t, EnvE2EAWSRunConcurrentServices)

	h := NewAWSTestHelper(t)
	project := requireAWSProject(t)
	repo := repository.NewWithPaths(
		filepath.Join(project.Dir, defaults.PlanFileName),
		filepath.Join(project.Dir, defaults.StateFileName),
	)
	planProject, err := repo.ReadPlan()
	if err != nil {
		t.Fatal("read concurrent-service plan")
	}
	stateProject, err := repo.ReadState()
	if err != nil {
		t.Fatal("read concurrent-service state")
	}
	scenario, err := validateConcurrentServicesScenario(planProject, stateProject)
	if err != nil {
		t.Fatal(err)
	}

	sourceRoot, err := livePreflightSourceRoot()
	if err != nil {
		t.Fatal("resolve source checkout for concurrent-service preflight")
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
	for _, service := range scenario.Services {
		for kind, componentID := range map[common.ComponentKind]string{
			common.ComponentKindService:  service.ID,
			common.ComponentKindEndpoint: scenario.Endpoints[service.ID].ID,
			common.ComponentKindKey:      scenario.Keys[scenario.Endpoints[service.ID].ID].ID,
		} {
			if err := recorder.Record(kind, componentID); err != nil {
				t.Fatal(err)
			}
		}
	}
	disarmFailureCleanup := registerConcurrentServiceFailureCleanup(t, h, project)

	initialCtx, initialCancel := context.WithTimeout(context.Background(), 25*time.Minute)
	initial := h.RunLiveContextDetachAfter(initialCtx, []string{"Starting service…"}, "deploy", "--yes", "--wait-services")
	initialCancel()
	initial.Output = redactLiveAPIKeys(initial.Output)
	if initial.ExitCode != 0 {
		t.Fatalf("initial concurrent-service deploy exited with code %d:\n%s", initial.ExitCode, initial.Output)
	}
	for _, required := range []string{"Provisioning 2 Services in Parallel", "Starting service", "Continuing without waiting for service startup"} {
		if !strings.Contains(initial.Output, required) {
			t.Fatalf("detached deploy is missing %q:\n%s", required, initial.Output)
		}
	}
	for _, forbidden := range []string{"All services are healthy", "Deployment complete"} {
		if strings.Contains(initial.Output, forbidden) {
			t.Fatalf("detached deploy printed a false %q footer", forbidden)
		}
	}

	afterDetach, err := repo.ReadState()
	if err != nil {
		t.Fatal("read state after concurrent-service detach")
	}
	detached, err := concurrentServiceIdentities(afterDetach, scenario, false)
	if err != nil {
		t.Fatal(err)
	}
	instanceCtx, instanceCancel := context.WithTimeout(context.Background(), 12*time.Minute)
	detached, err = waitForConcurrentServiceInstances(instanceCtx, execLiveProcessRunner{}, liveInventoryScope{
		ProjectID: project.ProjectID,
		Region:    project.Region,
		Profile:   project.Profile,
	}, detached)
	instanceCancel()
	if err != nil {
		t.Fatal(err)
	}

	resumeCtx, resumeCancel := context.WithTimeout(context.Background(), 75*time.Minute)
	resumed := h.RunLiveContextAttached(resumeCtx, "deploy", "--yes", "--wait-services")
	resumeCancel()
	resumed.Output = redactLiveAPIKeys(resumed.Output)
	if resumed.ExitCode != 0 {
		t.Fatalf("resumed concurrent-service deploy exited with code %d:\n%s", resumed.ExitCode, resumed.Output)
	}
	if !strings.Contains(resumed.Output, "Resuming In-flight Deployment Watch") {
		t.Fatalf("service deploy did not classify as resume:\n%s", resumed.Output)
	}
	if strings.Contains(resumed.Output, "Are you sure you want to proceed with deploying these changes?") {
		t.Fatal("service resume unexpectedly rendered apply confirmation")
	}
	if !strings.Contains(resumed.Output, "All services are healthy") {
		t.Fatalf("collective service watch did not report terminal health:\n%s", resumed.Output)
	}

	afterResume, err := repo.ReadState()
	if err != nil {
		t.Fatal("read state after concurrent-service resume")
	}
	active, err := concurrentServiceIdentities(afterResume, scenario, true)
	if err != nil {
		t.Fatal(err)
	}
	activeCtx, activeCancel := context.WithTimeout(context.Background(), 3*time.Minute)
	active, err = waitForConcurrentServiceInstances(activeCtx, execLiveProcessRunner{}, liveInventoryScope{
		ProjectID: project.ProjectID,
		Region:    project.Region,
		Profile:   project.Profile,
	}, active)
	activeCancel()
	if err != nil {
		t.Fatal(err)
	}
	if err := requireStableConcurrentServiceIdentities(detached, active); err != nil {
		t.Fatal(err)
	}

	httpClient := &http.Client{Timeout: 2 * time.Minute}
	for _, identity := range active {
		tokenCtx, tokenCancel := context.WithTimeout(context.Background(), time.Minute)
		token, tokenErr := readLiveKeySecret(tokenCtx, execLiveProcessRunner{}, liveInventoryScope{
			ProjectID: project.ProjectID,
			Region:    project.Region,
			Profile:   project.Profile,
		}, identity.KeyID, identity.KeySecretARN)
		tokenCancel()
		if tokenErr != nil {
			t.Fatal(tokenErr)
		}
		apiCtx, apiCancel := context.WithTimeout(context.Background(), 3*time.Minute)
		modelID, modelsObservation, chatObservation, apiErr := assertConcurrentServiceAPI(apiCtx, httpClient, identity.EndpointURL, token)
		apiCancel()
		token = ""
		if apiErr != nil {
			t.Fatal(apiErr)
		}
		if strings.TrimSpace(modelID) == "" || modelsObservation.StatusCode != http.StatusOK || chatObservation.StatusCode != http.StatusOK {
			t.Fatalf("service %s API assertions returned incomplete sanitized evidence", identity.ServiceID)
		}
	}

	settledPlan := h.RunLive("plan")
	if settledPlan.ExitCode != 0 || !strings.Contains(settledPlan.Output, "Result: NO CHANGES (0 operations)") {
		t.Fatalf("settled concurrent-service plan was not a no-op:\n%s", redactLiveAPIKeys(settledPlan.Output))
	}
	settledDeploy := h.RunLive("deploy", "--yes", "--wait-services")
	settledDeploy.Output = redactLiveAPIKeys(settledDeploy.Output)
	if settledDeploy.ExitCode != 0 || !strings.Contains(settledDeploy.Output, "Result: NO CHANGES (0 operations)") {
		t.Fatalf("settled concurrent-service deploy was not a no-op:\n%s", settledDeploy.Output)
	}

	deletePlan := h.RunLive("project", "delete", "--cascade", "--yes")
	if deletePlan.ExitCode != 0 {
		t.Fatalf("concurrent-service cascade planning exited with code %d:\n%s", deletePlan.ExitCode, redactLiveAPIKeys(deletePlan.Output))
	}
	teardownCtx, teardownCancel := context.WithTimeout(context.Background(), 60*time.Minute)
	teardown := h.RunLiveContextAttached(teardownCtx, "deploy", "--yes", "--keep-local-files", "--wait-services")
	teardownCancel()
	teardown.Output = redactLiveAPIKeys(teardown.Output)
	if teardown.ExitCode != 0 {
		t.Fatalf("concurrent-service teardown exited with code %d:\n%s", teardown.ExitCode, teardown.Output)
	}
	disarmFailureCleanup()

	audit := h.RunLive("project", "audit")
	if audit.ExitCode != 0 || !strings.Contains(audit.Output, "No orphaned resources found") {
		t.Fatalf("post-teardown audit was not clean:\n%s", redactLiveAPIKeys(audit.Output))
	}
	cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 10*time.Minute)
	err = waitForConcurrentServiceCloudAbsence(cleanupCtx, execLiveProcessRunner{}, liveInventoryScope{
		ProjectID: project.ProjectID,
		Region:    project.Region,
		Profile:   project.Profile,
	}, active)
	cleanupCancel()
	if err != nil {
		t.Fatal(err)
	}

	for _, identity := range active {
		t.Logf(
			"PASS service=%s instance=%s asg=%s target_group=%s endpoint=%s key=%s models=200 chat=200",
			identity.ServiceID,
			strings.Join(identity.InstanceIDs, ","),
			identity.ASGName,
			sanitizeLiveARN(identity.TargetGroupARN),
			identity.EndpointID,
			identity.KeyID,
		)
	}
	t.Logf("PASS cleanup project=%s: no active instance, ASG, target group, or tagged project resource remains", project.ProjectID)
}

func registerConcurrentServiceFailureCleanup(t *testing.T, h *TestHelper, project liveAWSProject) func() {
	t.Helper()
	return registerLiveFailureCleanup(t, liveFailureCleanup{
		Target: liveCleanupTarget{
			ProjectID:   project.ProjectID,
			Kind:        common.ComponentKindProject,
			ComponentID: project.ProjectID,
		},
		Timeout: 90 * time.Minute,
		Action: func(ctx context.Context, _ liveCleanupTarget) error {
			// Reconcile once so DEPLOYING services settle to ACTIVE or ERROR; cascade
			// correctly refuses to erase an in-flight rollout from the plan.
			_ = h.RunLiveContextAttached(ctx, "deploy", "--yes", "--wait-services")
			var planned *CmdResult
			for attempt := 0; attempt < 4; attempt++ {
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
				return fmt.Errorf("failure cleanup cascade planning did not settle:\n%s", redactLiveAPIKeys(planned.Output))
			}
			result := h.RunLiveContextAttached(ctx, "deploy", "--yes", "--keep-local-files", "--wait-services")
			if result.ExitCode != 0 {
				return fmt.Errorf("failure cleanup deploy exited with code %d:\n%s", result.ExitCode, redactLiveAPIKeys(result.Output))
			}
			return nil
		},
	})
}

func validateConcurrentServicesScenario(planProject plantypes.Project, stateProject state.Project) (concurrentServicesScenario, error) {
	if len(planProject.Images) != 1 || len(stateProject.Images) != 1 {
		return concurrentServicesScenario{}, fmt.Errorf("concurrent-service live row requires exactly one plan/state image")
	}
	image := planProject.Images[0]
	stateImage := stateProject.Images[0]
	if image.ID != stateImage.ID || common.HasOnDeploy(image.OnDeploy) || stateImage.Status != state.ImageStatusReady ||
		strings.TrimSpace(stateImage.Build.Destination.AMIID) == "" || image.Resolved == nil ||
		stateImage.Build.Destination.Fingerprint != image.Resolved.Fingerprint {
		return concurrentServicesScenario{}, fmt.Errorf("concurrent-service live row requires one settled READY launch image")
	}
	if err := validateQualifiedConcurrentServiceImage(image); err != nil {
		return concurrentServicesScenario{}, err
	}
	if !planProject.Network.FoundationDesired() || !planProject.Network.Edge.Enabled || stateProject.Network.Status != state.NetworkStatusReady || !stateProject.Network.EdgeDeployed() {
		return concurrentServicesScenario{}, fmt.Errorf("concurrent-service live row requires a settled READY network edge")
	}
	if len(planProject.Services) != 2 || len(planProject.Endpoints) != 2 || len(planProject.Keys) != 2 {
		return concurrentServicesScenario{}, fmt.Errorf("concurrent-service live row requires exactly two service/endpoint/key branches")
	}
	if len(stateProject.Services) != 0 || len(stateProject.Endpoints) != 0 || len(stateProject.Keys) != 0 {
		return concurrentServicesScenario{}, fmt.Errorf("concurrent-service live row requires fresh service, endpoint, and key state")
	}

	services := append([]plantypes.Service(nil), planProject.Services...)
	sort.Slice(services, func(i, j int) bool { return services[i].ID < services[j].ID })
	serviceIDs := make(map[string]bool, len(services))
	for _, service := range services {
		if err := validateLiveComponentID(common.ComponentKindService, service.ID); err != nil {
			return concurrentServicesScenario{}, err
		}
		if service.OnDeploy != common.ActionCreate || service.ImageID != image.ID || service.InstanceType != concurrentImagesInstanceType ||
			service.Architecture != "x86_64" || service.Accelerator != plantypes.ImageAcceleratorNVIDIA || service.GPU == nil ||
			service.GPU.Count != 1 || service.GPU.InstanceType != concurrentImagesInstanceType || service.Scaling.MinInstances != 1 ||
			service.Scaling.MaxInstances != 1 || service.TensorParallelSize != 1 {
			return concurrentServicesScenario{}, fmt.Errorf("service %s is outside the qualified one-A10G 1/1 service shape", service.ID)
		}
		serviceIDs[service.ID] = true
	}

	endpoints := make(map[string]plantypes.Endpoint, len(planProject.Endpoints))
	endpointIDs := make(map[string]bool, len(planProject.Endpoints))
	pathPrefixes := make(map[string]bool, len(planProject.Endpoints))
	for _, endpoint := range planProject.Endpoints {
		if err := validateLiveComponentID(common.ComponentKindEndpoint, endpoint.ID); err != nil {
			return concurrentServicesScenario{}, err
		}
		prefix := strings.TrimSpace(endpoint.PathPrefix)
		if endpoint.OnDeploy != common.ActionCreate || !serviceIDs[endpoint.ServiceID] || !endpoint.RequiresAuth() || endpoint.Hostname != "" ||
			prefix == "" || prefix == "/" || pathPrefixes[prefix] {
			return concurrentServicesScenario{}, fmt.Errorf("endpoint %s must be a distinct authenticated HTTP route for one scenario service", endpoint.ID)
		}
		if _, exists := endpoints[endpoint.ServiceID]; exists {
			return concurrentServicesScenario{}, fmt.Errorf("each scenario service must have exactly one endpoint")
		}
		endpoints[endpoint.ServiceID] = endpoint
		endpointIDs[endpoint.ID] = true
		pathPrefixes[prefix] = true
	}

	keys := make(map[string]plantypes.Key, len(planProject.Keys))
	for _, key := range planProject.Keys {
		if err := validateLiveComponentID(common.ComponentKindKey, key.ID); err != nil {
			return concurrentServicesScenario{}, err
		}
		if key.OnDeploy != common.ActionCreate || !endpointIDs[key.EndpointID] {
			return concurrentServicesScenario{}, fmt.Errorf("key %s must be pending for one scenario endpoint", key.ID)
		}
		if _, exists := keys[key.EndpointID]; exists {
			return concurrentServicesScenario{}, fmt.Errorf("each scenario endpoint must have exactly one key")
		}
		keys[key.EndpointID] = key
	}
	if len(endpoints) != 2 || len(keys) != 2 {
		return concurrentServicesScenario{}, fmt.Errorf("each service branch must contain one endpoint and key")
	}
	return concurrentServicesScenario{Image: image, Services: services, Endpoints: endpoints, Keys: keys}, nil
}

func validateQualifiedConcurrentServiceImage(image plantypes.Image) error {
	if image.InstanceType != concurrentImagesInstanceType || image.Resolved == nil || image.Resolved.Architecture != "x86_64" ||
		image.Resolved.Accelerator != plantypes.ImageAcceleratorNVIDIA || image.Resolved.GPU == nil ||
		image.Resolved.GPU.InstanceType != concurrentImagesInstanceType || image.Resolved.GPU.Count != 1 {
		return fmt.Errorf("ready image is outside the qualified x86_64/NVIDIA row")
	}
	hf := image.Resolved.Model.Source.HuggingFace
	if image.Resolved.Model.Source.Type != common.ModelSourceTypeHuggingFace || hf == nil || hf.RepoID != concurrentImagesQwenRepo ||
		hf.Revision != concurrentImagesQwenRevision || hf.PipelineTag != "text-generation" {
		return fmt.Errorf("ready image does not use the approved immutable Qwen fixture")
	}
	runtime := image.Resolved.Runtime
	if runtime.Type != plantypes.RuntimeTypeVLLM || runtime.Tag != concurrentImagesRuntimeTag || !strings.HasPrefix(runtime.Digest, "sha256:") {
		return fmt.Errorf("ready image does not use digest-pinned vllm@%s", concurrentImagesRuntimeTag)
	}
	return nil
}

func concurrentServiceIdentities(project state.Project, scenario concurrentServicesScenario, requireActive bool) ([]concurrentServiceIdentity, error) {
	identities := make([]concurrentServiceIdentity, 0, len(scenario.Services))
	for _, servicePlan := range scenario.Services {
		service, ok := stateServiceByID(project.Services, servicePlan.ID)
		if !ok || service.AWS == nil || service.AWS.DeployJournal == nil {
			return nil, fmt.Errorf("service %s is missing deployment state", servicePlan.ID)
		}
		if requireActive && service.Status != state.ServiceStatusActive {
			return nil, fmt.Errorf("service %s did not reach ACTIVE (status=%s)", service.ID, service.Status)
		}
		if !requireActive && service.Status != state.ServiceStatusDeploying {
			return nil, fmt.Errorf("service %s was not DEPLOYING at detach (status=%s)", service.ID, service.Status)
		}
		resources := service.AWS.DeployJournal.Resources
		asg := resources[types.ResourceKeyServiceASG]
		tg := resources[types.ResourceKeyServiceTG]
		logs := resources[types.ResourceKeyServiceLogGroup]
		asgName := firstNonEmpty(asg.Name, asg.ID)
		if !liveASGNamePattern.MatchString(asgName) || strings.TrimSpace(tg.ARN) == "" || strings.TrimSpace(logs.Name) == "" {
			return nil, fmt.Errorf("service %s is missing ASG, target-group, or log-group identity", service.ID)
		}

		identity := concurrentServiceIdentity{
			ServiceID:      service.ID,
			ASGName:        asgName,
			TargetGroupARN: tg.ARN,
			LogGroupName:   logs.Name,
		}
		if requireActive {
			endpointPlan := scenario.Endpoints[service.ID]
			endpoint, ok := stateEndpointByID(project.Endpoints, endpointPlan.ID)
			if !ok || endpoint.Status != state.EndpointStatusActive || endpoint.AWS == nil || strings.TrimSpace(endpoint.AWS.URL) == "" {
				return nil, fmt.Errorf("endpoint %s did not reach ACTIVE with a URL", endpointPlan.ID)
			}
			if endpoint.AWS.TargetGroupARN != identity.TargetGroupARN {
				return nil, fmt.Errorf("endpoint %s does not route to service %s target group", endpointPlan.ID, service.ID)
			}
			keyPlan := scenario.Keys[endpointPlan.ID]
			key, ok := stateKeyByID(project.Keys, keyPlan.ID)
			if !ok || key.Status != state.KeyStatusActive || key.AWS == nil || strings.TrimSpace(key.AWS.SecretARN) == "" {
				return nil, fmt.Errorf("key %s did not reach ACTIVE with a secret", keyPlan.ID)
			}
			identity.EndpointID = endpoint.ID
			identity.EndpointURL = endpoint.AWS.URL
			identity.KeyID = key.ID
			identity.KeySecretARN = key.AWS.SecretARN
		}
		identities = append(identities, identity)
	}
	return identities, nil
}

func stateServiceByID(services []state.Service, id string) (state.Service, bool) {
	for _, service := range services {
		if service.ID == id {
			return service, true
		}
	}
	return state.Service{}, false
}

func stateEndpointByID(endpoints []state.Endpoint, id string) (state.Endpoint, bool) {
	for _, endpoint := range endpoints {
		if endpoint.ID == id {
			return endpoint, true
		}
	}
	return state.Endpoint{}, false
}

func stateKeyByID(keys []state.Key, id string) (state.Key, bool) {
	for _, key := range keys {
		if key.ID == id {
			return key, true
		}
	}
	return state.Key{}, false
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if value = strings.TrimSpace(value); value != "" {
			return value
		}
	}
	return ""
}

type liveASGInventory struct {
	AutoScalingGroups []struct {
		AutoScalingGroupName string `json:"AutoScalingGroupName"`
		Instances            []struct {
			InstanceID     string `json:"InstanceId"`
			LifecycleState string `json:"LifecycleState"`
		} `json:"Instances"`
	} `json:"AutoScalingGroups"`
}

func waitForConcurrentServiceInstances(ctx context.Context, runner liveProcessRunner, scope liveInventoryScope, identities []concurrentServiceIdentity) ([]concurrentServiceIdentity, error) {
	ticker := time.NewTicker(15 * time.Second)
	defer ticker.Stop()
	for {
		instances, err := queryConcurrentServiceASGInstances(ctx, runner, scope, identities)
		if err != nil {
			return nil, err
		}
		complete := true
		result := append([]concurrentServiceIdentity(nil), identities...)
		for index := range result {
			ids := instances[result[index].ASGName]
			if len(ids) != 1 {
				complete = false
				continue
			}
			result[index].InstanceIDs = append([]string(nil), ids...)
		}
		if complete {
			return result, nil
		}
		select {
		case <-ctx.Done():
			return nil, fmt.Errorf("services did not each obtain exactly one instance before deadline")
		case <-ticker.C:
		}
	}
}

func queryConcurrentServiceASGInstances(ctx context.Context, runner liveProcessRunner, scope liveInventoryScope, identities []concurrentServiceIdentity) (map[string][]string, error) {
	base, err := liveAWSInventoryBaseArgs(scope)
	if err != nil {
		return nil, err
	}
	if runner == nil {
		return nil, fmt.Errorf("service inventory process runner is required")
	}
	names := make([]string, 0, len(identities))
	for _, identity := range identities {
		if !liveASGNamePattern.MatchString(identity.ASGName) {
			return nil, fmt.Errorf("invalid ASG name for service inventory")
		}
		names = append(names, identity.ASGName)
	}
	args := append([]string{"autoscaling", "describe-auto-scaling-groups", "--auto-scaling-group-names"}, names...)
	args = append(args, "--output", "json")
	args = append(args, base...)
	output, err := runner.Run(ctx, "aws", args...)
	if err != nil {
		return nil, fmt.Errorf("query service ASG inventory: %w", err)
	}
	if len(output) > maxLiveInventoryOutputBytes {
		return nil, fmt.Errorf("service ASG inventory exceeded bounded output")
	}
	var decoded liveASGInventory
	if err := json.Unmarshal(output, &decoded); err != nil {
		return nil, fmt.Errorf("decode service ASG inventory")
	}
	result := make(map[string][]string, len(decoded.AutoScalingGroups))
	for _, group := range decoded.AutoScalingGroups {
		result[group.AutoScalingGroupName] = []string{}
		for _, instance := range group.Instances {
			if !liveInstancePattern.MatchString(instance.InstanceID) {
				return nil, fmt.Errorf("service ASG inventory returned an invalid instance ID")
			}
			result[group.AutoScalingGroupName] = append(result[group.AutoScalingGroupName], instance.InstanceID)
		}
		sort.Strings(result[group.AutoScalingGroupName])
	}
	return result, nil
}

func requireStableConcurrentServiceIdentities(before, after []concurrentServiceIdentity) error {
	if len(before) != len(after) {
		return fmt.Errorf("service identity count changed across resume")
	}
	byID := make(map[string]concurrentServiceIdentity, len(before))
	for _, identity := range before {
		byID[identity.ServiceID] = identity
	}
	seenASGs := map[string]bool{}
	seenTGs := map[string]bool{}
	seenInstances := map[string]bool{}
	for _, identity := range after {
		prior, ok := byID[identity.ServiceID]
		if !ok || prior.ASGName != identity.ASGName || prior.TargetGroupARN != identity.TargetGroupARN || strings.Join(prior.InstanceIDs, ",") != strings.Join(identity.InstanceIDs, ",") {
			return fmt.Errorf("service %s changed ASG, target group, or instance across resume", identity.ServiceID)
		}
		if seenASGs[identity.ASGName] || seenTGs[identity.TargetGroupARN] || len(identity.InstanceIDs) != 1 || seenInstances[identity.InstanceIDs[0]] {
			return fmt.Errorf("concurrent services do not have distinct one-instance resource identities")
		}
		seenASGs[identity.ASGName] = true
		seenTGs[identity.TargetGroupARN] = true
		seenInstances[identity.InstanceIDs[0]] = true
	}
	return nil
}

func readLiveKeySecret(ctx context.Context, runner liveProcessRunner, scope liveInventoryScope, keyID, secretARN string) (string, error) {
	base, err := liveAWSInventoryBaseArgs(scope)
	if err != nil {
		return "", err
	}
	if err := validateLiveComponentID(common.ComponentKindKey, keyID); err != nil {
		return "", err
	}
	expectedName := defaults.ProjectKeySecretName(scope.ProjectID, keyID)
	if runner == nil || !strings.HasPrefix(secretARN, "arn:") || !strings.Contains(secretARN, ":secretsmanager:") ||
		!strings.Contains(secretARN, ":secret:"+expectedName) {
		return "", fmt.Errorf("valid key secret identity and process runner are required")
	}
	args := []string{"secretsmanager", "get-secret-value", "--secret-id", secretARN, "--query", "SecretString", "--output", "text"}
	args = append(args, base...)
	output, err := runner.Run(ctx, "aws", args...)
	if err != nil {
		if expiredAWSRead(err) {
			return "", errReadExpired
		}
		return "", fmt.Errorf("read deployed API key secret")
	}
	token := strings.TrimSpace(string(output))
	if !liveAPIKeyPattern.MatchString(token) || liveAPIKeyPattern.FindString(token) != token {
		return "", fmt.Errorf("deployed API key secret had an invalid format")
	}
	return token, nil
}

func assertConcurrentServiceAPI(ctx context.Context, client liveHTTPDoer, baseURL, token string) (string, liveHTTPObservation, liveHTTPObservation, error) {
	modelID, modelsObservation, err := waitForLiveModelList(ctx, client, baseURL, token)
	if err != nil {
		return "", modelsObservation, liveHTTPObservation{}, err
	}
	body, err := json.Marshal(map[string]any{
		"model":      modelID,
		"messages":   []map[string]string{{"role": "user", "content": "Reply with one short word."}},
		"max_tokens": 8,
	})
	if err != nil {
		return "", modelsObservation, liveHTTPObservation{}, fmt.Errorf("build bounded chat request")
	}
	request, err := http.NewRequest(http.MethodPost, strings.TrimRight(baseURL, "/")+"/v1/chat/completions", bytes.NewReader(body))
	if err != nil {
		return "", modelsObservation, liveHTTPObservation{}, fmt.Errorf("build chat request")
	}
	request.Header.Set("Authorization", "Bearer "+token)
	request.Header.Set("Content-Type", "application/json")
	chatObservation, err := assertLiveJSONResponse(ctx, client, request, http.StatusOK, liveJSONShape{
		RequiredNonEmptyStrings: []string{"id"},
		RequiredNonEmptyArrays:  []string{"choices"},
	})
	if err != nil {
		return "", modelsObservation, chatObservation, err
	}
	return modelID, modelsObservation, chatObservation, nil
}

func waitForLiveModelList(ctx context.Context, client liveHTTPDoer, baseURL, token string) (string, liveHTTPObservation, error) {
	ticker := time.NewTicker(10 * time.Second)
	defer ticker.Stop()
	var last liveHTTPObservation
	for {
		request, err := http.NewRequest(http.MethodGet, strings.TrimRight(baseURL, "/")+"/v1/models", nil)
		if err != nil {
			return "", last, fmt.Errorf("build model-list request")
		}
		request.Header.Set("Authorization", "Bearer "+token)
		modelID, observation, err := readLiveModelID(ctx, client, request)
		last = observation
		if err == nil {
			return modelID, observation, nil
		}
		select {
		case <-ctx.Done():
			return "", last, fmt.Errorf("model-list route did not become available before deadline")
		case <-ticker.C:
		}
	}
}

func readLiveModelID(ctx context.Context, client liveHTTPDoer, request *http.Request) (string, liveHTTPObservation, error) {
	response, observation, err := executeLiveHTTPRequest(ctx, client, request)
	if err != nil {
		return "", observation, err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return "", observation, fmt.Errorf("route %s returned HTTP %d, want 200", observation.Route, response.StatusCode)
	}
	body, err := readBoundedLiveHTTPBody(response.Body)
	if err != nil {
		return "", observation, err
	}
	var document struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &document); err != nil || len(document.Data) == 0 || strings.TrimSpace(document.Data[0].ID) == "" {
		return "", observation, fmt.Errorf("route %s did not return a non-empty model list", observation.Route)
	}
	observation.Shape = "data non-empty array; first model id non-empty"
	return strings.TrimSpace(document.Data[0].ID), observation, nil
}

func waitForConcurrentServiceCloudAbsence(ctx context.Context, runner liveProcessRunner, scope liveInventoryScope, identities []concurrentServiceIdentity) error {
	ticker := time.NewTicker(15 * time.Second)
	defer ticker.Stop()
	for {
		inventory, err := queryConcurrentServiceCloudInventory(ctx, runner, scope, identities)
		if err != nil {
			if errors.Is(ctx.Err(), context.DeadlineExceeded) {
				return finalConcurrentServiceCloudAbsenceProbe(runner, scope, identities)
			}
			return err
		}
		if inventory.empty() {
			return nil
		}
		select {
		case <-ctx.Done():
			if errors.Is(ctx.Err(), context.DeadlineExceeded) {
				return finalConcurrentServiceCloudAbsenceProbe(runner, scope, identities)
			}
			return ctx.Err()
		case <-ticker.C:
		}
	}
}

type concurrentServiceCloudInventory struct {
	remainingASGs      int
	remainingInstances int
	activeInstances    int
	remainingTGs       int
	remainingSnapshots int
	remainingNATs      int
	liveTagged         int
}

func (inventory concurrentServiceCloudInventory) empty() bool {
	return inventory.remainingASGs == 0 && inventory.remainingInstances == 0 && inventory.activeInstances == 0 &&
		inventory.remainingTGs == 0 && inventory.remainingSnapshots == 0 && inventory.remainingNATs == 0 && inventory.liveTagged == 0
}

func (inventory concurrentServiceCloudInventory) cleanupError() error {
	return fmt.Errorf(
		"service cleanup remained non-empty: asgs=%d asg_instances=%d active_project_instances=%d target_groups=%d snapshots=%d nat_gateways=%d tagged=%d",
		inventory.remainingASGs,
		inventory.remainingInstances,
		inventory.activeInstances,
		inventory.remainingTGs,
		inventory.remainingSnapshots,
		inventory.remainingNATs,
		inventory.liveTagged,
	)
}

func queryConcurrentServiceCloudInventory(ctx context.Context, runner liveProcessRunner, scope liveInventoryScope, identities []concurrentServiceIdentity) (concurrentServiceCloudInventory, error) {
	instances, err := queryConcurrentServiceASGInstances(ctx, runner, scope, identities)
	if err != nil {
		return concurrentServiceCloudInventory{}, err
	}
	inventory := concurrentServiceCloudInventory{}
	for _, identity := range identities {
		if ids, exists := instances[identity.ASGName]; exists {
			inventory.remainingASGs++
			inventory.remainingInstances += len(ids)
		}
	}
	inventory.remainingTGs, err = queryConcurrentServiceTargetGroups(ctx, runner, scope, identities)
	if err != nil {
		return concurrentServiceCloudInventory{}, err
	}
	inventory.activeInstances, err = queryConcurrentServiceActiveProjectInstances(ctx, runner, scope)
	if err != nil {
		return concurrentServiceCloudInventory{}, err
	}
	inventory.remainingSnapshots, err = queryConcurrentServiceProjectSnapshots(ctx, runner, scope)
	if err != nil {
		return concurrentServiceCloudInventory{}, err
	}
	inventory.remainingNATs, err = queryConcurrentServiceProjectNATGateways(ctx, runner, scope)
	if err != nil {
		return concurrentServiceCloudInventory{}, err
	}
	tagged, err := queryLiveProjectTagInventory(ctx, runner, scope)
	if err != nil {
		return concurrentServiceCloudInventory{}, err
	}
	for _, resource := range tagged {
		if !concurrentServiceTagCoveredByDirectInventory(resource.ARN) {
			inventory.liveTagged++
		}
	}
	return inventory, nil
}

func finalConcurrentServiceCloudAbsenceProbe(runner liveProcessRunner, scope liveInventoryScope, identities []concurrentServiceIdentity) error {
	// A polling context may expire between an eventual-consistency update and
	// the next AWS CLI launch. Use one fresh, tightly bounded probe so a clean
	// account is not reported as a cleanup failure solely because the prior
	// command inherited an expired context.
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	inventory, err := queryConcurrentServiceCloudInventory(ctx, runner, scope, identities)
	if err != nil {
		return fmt.Errorf("final service cleanup inventory: %w", err)
	}
	if inventory.empty() {
		return nil
	}
	return inventory.cleanupError()
}

func queryConcurrentServiceActiveProjectInstances(ctx context.Context, runner liveProcessRunner, scope liveInventoryScope) (int, error) {
	base, err := liveAWSInventoryBaseArgs(scope)
	if err != nil {
		return 0, err
	}
	if runner == nil {
		return 0, fmt.Errorf("active project instance process runner is required")
	}
	args := []string{
		"ec2", "describe-instances", "--filters",
		"Name=tag:" + awstags.KeyProjectID + ",Values=" + scope.ProjectID,
		"Name=instance-state-name,Values=pending,running,shutting-down,stopping,stopped",
		"--output", "json",
	}
	args = append(args, base...)
	output, err := runner.Run(ctx, "aws", args...)
	if err != nil {
		return 0, fmt.Errorf("query active project instances: %w", err)
	}
	if len(output) > maxLiveInventoryOutputBytes {
		return 0, fmt.Errorf("active project instance inventory exceeded bounded output")
	}
	var decoded struct {
		Reservations []struct {
			Instances []struct {
				ID string `json:"InstanceId"`
			} `json:"Instances"`
		} `json:"Reservations"`
	}
	if err := json.Unmarshal(output, &decoded); err != nil {
		return 0, fmt.Errorf("decode active project instance inventory")
	}
	count := 0
	for _, reservation := range decoded.Reservations {
		for _, instance := range reservation.Instances {
			if !liveInstancePattern.MatchString(instance.ID) {
				return 0, fmt.Errorf("active project inventory returned an invalid instance ID")
			}
			count++
		}
	}
	return count, nil
}

func queryConcurrentServiceProjectSnapshots(ctx context.Context, runner liveProcessRunner, scope liveInventoryScope) (int, error) {
	base, err := liveAWSInventoryBaseArgs(scope)
	if err != nil {
		return 0, err
	}
	if runner == nil {
		return 0, fmt.Errorf("project snapshot process runner is required")
	}
	args := []string{
		"ec2", "describe-snapshots", "--owner-ids", "self", "--filters",
		"Name=tag:" + awstags.KeyProjectID + ",Values=" + scope.ProjectID,
		"--output", "json",
	}
	args = append(args, base...)
	output, err := runner.Run(ctx, "aws", args...)
	if err != nil {
		return 0, fmt.Errorf("query project snapshot inventory: %w", err)
	}
	if len(output) > maxLiveInventoryOutputBytes {
		return 0, fmt.Errorf("project snapshot inventory exceeded bounded output")
	}
	var decoded struct {
		Snapshots []struct {
			ID string `json:"SnapshotId"`
		} `json:"Snapshots"`
	}
	if err := json.Unmarshal(output, &decoded); err != nil {
		return 0, fmt.Errorf("decode project snapshot inventory")
	}
	for _, snapshot := range decoded.Snapshots {
		if !liveSnapshotIDPattern.MatchString(snapshot.ID) {
			return 0, fmt.Errorf("project snapshot inventory returned an invalid snapshot ID")
		}
	}
	return len(decoded.Snapshots), nil
}

func queryConcurrentServiceProjectNATGateways(ctx context.Context, runner liveProcessRunner, scope liveInventoryScope) (int, error) {
	base, err := liveAWSInventoryBaseArgs(scope)
	if err != nil {
		return 0, err
	}
	if runner == nil {
		return 0, fmt.Errorf("project NAT gateway process runner is required")
	}
	args := []string{
		"ec2", "describe-nat-gateways", "--filter",
		"Name=tag:" + awstags.KeyProjectID + ",Values=" + scope.ProjectID,
		"--output", "json",
	}
	args = append(args, base...)
	output, err := runner.Run(ctx, "aws", args...)
	if err != nil {
		return 0, fmt.Errorf("query project NAT gateway inventory: %w", err)
	}
	if len(output) > maxLiveInventoryOutputBytes {
		return 0, fmt.Errorf("project NAT gateway inventory exceeded bounded output")
	}
	var decoded struct {
		NATGateways []struct {
			ID    string `json:"NatGatewayId"`
			State string `json:"State"`
		} `json:"NatGateways"`
	}
	if err := json.Unmarshal(output, &decoded); err != nil {
		return 0, fmt.Errorf("decode project NAT gateway inventory")
	}
	remaining := 0
	for _, gateway := range decoded.NATGateways {
		if !strings.HasPrefix(gateway.ID, "nat-") {
			return 0, fmt.Errorf("project NAT gateway inventory returned an invalid NAT gateway ID")
		}
		if !strings.EqualFold(strings.TrimSpace(gateway.State), "deleted") {
			remaining++
		}
	}
	return remaining, nil
}

func queryConcurrentServiceTargetGroups(ctx context.Context, runner liveProcessRunner, scope liveInventoryScope, identities []concurrentServiceIdentity) (int, error) {
	base, err := liveAWSInventoryBaseArgs(scope)
	if err != nil {
		return 0, err
	}
	args := append([]string{"elbv2", "describe-target-groups", "--output", "json"}, base...)
	output, err := runner.Run(ctx, "aws", args...)
	if err != nil {
		return 0, fmt.Errorf("query target-group inventory: %w", err)
	}
	if len(output) > maxLiveInventoryOutputBytes {
		return 0, fmt.Errorf("target-group inventory exceeded bounded output")
	}
	var decoded struct {
		TargetGroups []struct {
			ARN string `json:"TargetGroupArn"`
		} `json:"TargetGroups"`
	}
	if err := json.Unmarshal(output, &decoded); err != nil {
		return 0, fmt.Errorf("decode target-group inventory")
	}
	wanted := make(map[string]bool, len(identities))
	for _, identity := range identities {
		wanted[identity.TargetGroupARN] = true
	}
	remaining := 0
	for _, targetGroup := range decoded.TargetGroups {
		if wanted[targetGroup.ARN] {
			remaining++
		}
	}
	return remaining, nil
}

func concurrentServiceTagCoveredByDirectInventory(arn string) bool {
	for _, fragment := range []string{":instance/", ":autoScalingGroup:", ":targetgroup/", ":snapshot/", ":natgateway/"} {
		if strings.Contains(arn, fragment) {
			return true
		}
	}
	return false
}

func liveAWSInventoryBaseArgs(scope liveInventoryScope) ([]string, error) {
	if err := validateLiveComponentID(common.ComponentKindProject, strings.TrimSpace(scope.ProjectID)); err != nil {
		return nil, err
	}
	if err := awsregion.Validate(strings.TrimSpace(scope.Region)); err != nil {
		return nil, err
	}
	if profile := strings.TrimSpace(scope.Profile); profile != "" && !liveAWSProfilePattern.MatchString(profile) {
		return nil, fmt.Errorf("invalid AWS profile for live inventory")
	}
	base := []string{"--region", scope.Region, "--no-cli-pager"}
	if scope.Profile != "" {
		base = append(base, "--profile", scope.Profile)
	}
	return base, nil
}

func redactLiveAPIKeys(value string) string {
	return liveAPIKeyPattern.ReplaceAllString(value, "<redacted-api-key>")
}

func sanitizeLiveARN(value string) string {
	parts := strings.SplitN(value, ":", 6)
	if len(parts) == 6 && parts[0] == "arn" {
		parts[4] = "<account>"
		return strings.Join(parts, ":")
	}
	return value
}
