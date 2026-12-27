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

package deploy

import (
	"bytes"
	"context"
	"lvx-deploy/internal/deploy/deployment"
	"lvx-deploy/internal/deploy/render"
	"slices"
	"strings"
	"testing"
	"time"

	"lvx-deploy/internal/clioutput"
	"lvx-deploy/internal/clioutput/styles"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

type multiImageLaunchRecorder struct {
	stubCloudProvider
	calls       int
	launchModes []bool
	imageIDs    [][]string
}

func (p *multiImageLaunchRecorder) EnsureImageBuilds(
	_ context.Context, _, _, _ string,
	images []plan.Image, _ []state.Image, _ []state.Model, _ *state.WorkerInfra, opts *ImageBuildOptions,
) ([]state.Image, *state.WorkerInfra, error) {
	p.calls++
	launch := opts == nil || opts.LaunchWorkers
	p.launchModes = append(p.launchModes, launch)
	ids := make([]string, 0, len(images))
	result := make([]state.Image, 0, len(images))
	for i, image := range images {
		ids = append(ids, image.ID)
		result = append(result, state.Image{
			Component: state.ComponentIDName(image.ID, image.Name),
			Status:    state.ImageStatusBuilding,
			Build: state.ImageBuild{
				Status: common.StagingTaskStatusRunning,
				TaskID: "tsk-build-" + image.ID,
				Worker: &common.StagingWorkerSnapshot{
					ID:         image.ID,
					InstanceID: "i-worker-" + string(rune('a'+i)),
					Status:     common.StagingWorkerStatusRunning,
				},
			},
		})
	}
	p.imageIDs = append(p.imageIDs, ids)
	return result, &state.WorkerInfra{IAMRoleName: "shared-image-role"}, nil
}

func TestMultiImageWorkersLaunchOnceAndResumePreservesIdentity(t *testing.T) {
	images := []plan.Image{
		multiResourcePlanImage("img-alpha", "alpha", "mdl-alpha", "sha256:alpha"),
		multiResourcePlanImage("img-beta", "beta", "mdl-beta", "sha256:beta"),
	}
	provider := &multiImageLaunchRecorder{}
	network := multiResourceReadyFoundation()
	var renderBuf strings.Builder
	renderer := render.NewRendererWithWriter(&renderBuf).WithInteractive(false)
	o := &Orchestrator{
		Project: &types.Project{
			ID: "prj-multi",
			Assets: types.ProjectAssets{
				Images: images,
				StateModels: []state.Model{
					{Component: state.ComponentID("mdl-alpha"), Status: state.ModelStatusReady},
					{Component: state.ComponentID("mdl-beta"), Status: state.ModelStatusReady},
				},
			},
			Network: &types.Network{
				Plan:  types.NetworkConfig{Foundation: types.NetworkFoundationConfig{Enabled: true}},
				State: network,
			},
		},
		StateProject: testObserved(&types.Project{
			ID: "prj-multi",
			StateProvider: state.ProjectProvider{AWS: &state.ProviderAWS{
				Region:  "us-west-2",
				Storage: state.Storage{BucketName: "bucket"},
				Secrets: state.ProviderSecrets{DockerHub: state.DockerHubSecret{CredentialsSecretARN: "arn:docker"}},
			}},
			Network: &types.Network{State: network},
			Assets: types.ProjectAssets{StateModels: []state.Model{
				{Component: state.ComponentID("mdl-alpha"), Status: state.ModelStatusReady},
				{Component: state.ComponentID("mdl-beta"), Status: state.ModelStatusReady},
			}}}),
		Providers: map[common.Provider]CloudProvider{common.ProviderAWS: provider},
		renderer:  renderer,
	}
	attachTestWorkspace(o, nil)

	architectures, err := RequiredLvxAuthArchitectures(images)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(architectures, []string{"amd64"}) {
		t.Fatalf("lvx-auth architectures = %v, want one shared amd64 preparation", architectures)
	}

	if err := o.deployImageBuildWorkers(context.Background()); err != nil {
		t.Fatal(err)
	}
	if provider.calls != 1 || !slices.Equal(provider.launchModes, []bool{true}) {
		t.Fatalf("launch calls=%d modes=%v, want one launch call", provider.calls, provider.launchModes)
	}
	if len(provider.imageIDs) != 1 || !slices.Equal(provider.imageIDs[0], []string{"img-alpha", "img-beta"}) {
		t.Fatalf("launch image IDs = %v", provider.imageIDs)
	}

	wantIdentity := multiResourceImageIdentities(o.StateProject.Images)
	if !slices.Equal(wantIdentity, []string{
		"img-alpha|tsk-build-img-alpha|i-worker-a",
		"img-beta|tsk-build-img-beta|i-worker-b",
	}) {
		t.Fatalf("launched identities = %v", wantIdentity)
	}

	// Detaching changes only the local watch; both remote identities remain in state.
	renderer.StartImageBuildWatch(false)
	renderer.UpdateImageBuildWatch(o.StateProject.Images, images, assetNamesFromImages(images))
	renderer.OnStagingSkipped()
	renderer.EndStagingWatch()
	if got := multiResourceImageIdentities(o.StateProject.Images); !slices.Equal(got, wantIdentity) {
		t.Fatalf("detach changed task/worker identities: got %v want %v", got, wantIdentity)
	}
	if out := renderBuf.String(); !strings.Contains(out, "resume in-flight deployment watch") || strings.Contains(out, "Image build complete") {
		t.Fatalf("detach output must direct resume without claiming completion:\n%s", out)
	}

	// A resumed deploy must watch the two persisted tasks, not launch replacements.
	o.ResumeMode = true
	o.Project.Assets.StateImages = append([]state.Image(nil), o.StateProject.Images...)
	if err := o.deployImageBuildWorkers(context.Background()); err != nil {
		t.Fatal(err)
	}
	if provider.calls != 1 {
		t.Fatalf("EnsureImageBuilds calls after resume = %d, want 1", provider.calls)
	}
	if got := multiResourceImageIdentities(o.StateProject.Images); !slices.Equal(got, wantIdentity) {
		t.Fatalf("resume changed task/worker identities: got %v want %v", got, wantIdentity)
	}
}

func TestMultiImageResumeCatchUpGolden(t *testing.T) {
	r, buf := testRenderer(false)
	r.WithLiveFooter(false)
	now := time.Date(2026, 10, 30, 12, 0, 0, 0, time.UTC)
	r.WithClock(func() time.Time { return now })
	images := []plan.Image{
		{Component: plan.ComponentIDName("img-alpha", "alpha")},
		{Component: plan.ComponentIDName("img-beta", "beta")},
	}
	states := []state.Image{
		multiResourceBuildingImage("img-alpha", "alpha", "tsk-alpha", "i-worker-a", []common.ImageBuildStepProgress{
			{Step: 1, Status: "completed", Message: "Booting image build worker (i-worker-a)"},
			{Step: 2, Status: "completed", Message: "Pulling runtime image"},
			{Step: 7, Status: "completed", Message: "Starting inference container"},
			{Step: 8, Status: "running", Message: "Waiting for health check"},
		}, 8),
		multiResourceBuildingImage("img-beta", "beta", "tsk-beta", "i-worker-b", []common.ImageBuildStepProgress{
			{Step: 1, Status: "completed", Message: "Booting image build worker (i-worker-b)"},
			{Step: 2, Status: "running", Message: "Pulling runtime image"},
		}, 2),
	}

	r.StartImageBuildWatch(true)
	r.UpdateImageBuildWatch(states, images, nil)
	now = now.Add(45 * time.Second)
	states[0].Status = state.ImageStatusReady
	states[0].Build.Status = common.StagingTaskStatusSucceeded
	states[0].Build.CompletedAt = &now
	states[0].Build.Destination.AMIID = "ami-alpha"
	states[1].Build.Progress = common.StagingProgress{
		Step:  4,
		Steps: 12,
		Checklist: []common.ImageBuildStepProgress{
			{Step: 1, Status: "completed", Message: "Booting image build worker (i-worker-b)"},
			{Step: 2, Status: "completed", Message: "Pulling runtime image"},
			{Step: 4, Status: "running", Message: "Copying staged model onto build worker for bake"},
		},
	}
	r.UpdateImageBuildWatch(states, images, nil)

	got := buf.String()
	if strings.Count(got, "Catching up on completed build steps from the worker") != 2 {
		t.Fatalf("expected one catch-up caption per image:\n%s", got)
	}
	if !strings.Contains(got, "Waiting for health check\n\nCatching up on completed build steps from the worker") {
		t.Fatalf("second image catch-up must be separated from the first image's subtasks:\n%s", got)
	}
	if strings.Index(got, "Completed image build: alpha") > strings.LastIndex(got, "beta (img-beta): 4/12") {
		t.Fatalf("fast image completion must render while the slow image remains active:\n%s", got)
	}
	clioutput.AssertGolden(t, "multi_image_resume_catch_up", got)
}

func TestMultiImageCatchUpCaptionUsesMutedStyle(t *testing.T) {
	var buf bytes.Buffer
	r := render.NewRendererWithStyles(clioutput.NewBlockWriter(&buf), styles.New(true))
	r.WithLiveFooter(false)
	image := plan.Image{Component: plan.ComponentIDName("img-alpha", "alpha")}
	stateImage := multiResourceBuildingImage("img-alpha", "alpha", "tsk-alpha", "i-worker-a", []common.ImageBuildStepProgress{
		{Step: 1, Status: "completed", Message: "Booting image build worker (i-worker-a)"},
		{Step: 8, Status: "running", Message: "Waiting for health check"},
	}, 8)

	r.StartImageBuildWatch(true)
	r.UpdateImageBuildWatch([]state.Image{stateImage}, []plan.Image{image}, nil)
	caption := "Catching up on completed build steps from the worker"
	if styled := styles.New(true).Muted(caption); styled == caption || !strings.Contains(buf.String(), styled) {
		t.Fatalf("catch-up caption is not rendered with the muted token: %q", buf.String())
	}
}

func TestMultiImagePartialFailureGolden(t *testing.T) {
	r, buf := testRenderer(false)
	r.WithLiveFooter(false)
	now := time.Date(2026, 10, 30, 12, 10, 0, 0, time.UTC)
	r.WithClock(func() time.Time { return now })
	images := []plan.Image{
		{Component: plan.ComponentIDName("img-alpha", "alpha")},
		{Component: plan.ComponentIDName("img-beta", "beta")},
	}
	states := []state.Image{
		{
			Component: state.ComponentIDName("img-alpha", "alpha"),
			Status:    state.ImageStatusReady,
			Build: state.ImageBuild{
				Status:      common.StagingTaskStatusSucceeded,
				TaskID:      "tsk-alpha",
				CompletedAt: &now,
				Destination: state.ImageDestination{AMIID: "ami-alpha"},
			},
		},
		{
			Component: state.ComponentIDName("img-beta", "beta"),
			Status:    state.ImageStatusError,
			Build: state.ImageBuild{
				Status: common.StagingTaskStatusFailed,
				TaskID: "tsk-beta",
				Error: &common.StagingError{
					Code:    "image_build.container_exited",
					Summary: "inference container exited before becoming healthy",
				},
			},
		},
	}

	result, terminal := imageBuildWatchTerminalResult(states, images)
	if !terminal || result.Outcome != imageBuildWatchPartiallyFailed || result.Succeeded != 1 || result.Failed != 1 {
		t.Fatalf("terminal result = %+v, terminal=%v", result, terminal)
	}

	r.Header()
	r.StartImageBuildWatch(false)
	r.UpdateImageBuildWatch(states, images, nil)
	r.EndImageBuildWatchFailed()
	r.OnImageBuildPartialFailure(states, images, assetNamesFromImages(images))
	r.EndFailedDeployment()
	got := buf.String()
	for _, forbidden := range []string{"Image build complete", "Deployment complete"} {
		if strings.Contains(got, forbidden) {
			t.Fatalf("partial failure printed %q:\n%s", forbidden, got)
		}
	}
	clioutput.AssertGolden(t, "multi_image_partial_failure", got)
}

func TestTwoServicesShareReadyImageAndRenderCollectiveBootstrapGolden(t *testing.T) {
	image := plan.Image{
		Component: plan.ComponentIDName("img-shared", "shared"),
		Resolved:  &plan.ImageResolution{Fingerprint: "sha256:shared"},
	}
	ready := state.Image{
		Component: state.ComponentIDName("img-shared", "shared"),
		Status:    state.ImageStatusReady,
		Build: state.ImageBuild{Destination: state.ImageDestination{
			AMIID:       "ami-shared",
			Fingerprint: "sha256:shared",
		}},
	}
	services := []types.Service{
		{ID: "srv-alpha", OnDeploy: common.ActionCreate, Plan: types.ServiceConfig{Name: "api-alpha", ImageID: "img-shared"}},
		{ID: "srv-beta", OnDeploy: common.ActionCreate, Plan: types.ServiceConfig{Name: "api-beta", ImageID: "img-shared"}},
	}
	o := &Orchestrator{
		Project:      &types.Project{Services: services, Assets: types.ProjectAssets{Images: []plan.Image{image}}},
		renderer:     render.NewRendererWithWriter(&strings.Builder{}),
		StateProject: testObserved(&types.Project{Assets: types.ProjectAssets{StateImages: []state.Image{ready}}}),
	}
	attachTestWorkspace(o, nil)
	jobs := o.collectProvisionJobs()
	if len(jobs) != 2 || jobs[0].service.Plan.ImageID != "img-shared" || jobs[1].service.Plan.ImageID != "img-shared" {
		t.Fatalf("provision jobs = %+v, want two services using img-shared", jobs)
	}

	r, buf := testRenderer(false)
	r.WithLiveFooter(false)
	now := time.Date(2026, 10, 30, 12, 20, 0, 0, time.UTC)
	r.WithClock(func() time.Time { return now })
	r.StartServiceBootstrapWatch()
	r.UpdateServiceBootstrapWatch([]deployment.ServiceBootstrapStatus{
		{ServiceID: "srv-alpha", ServiceName: "api-alpha", Healthy: 1, Total: 1, Ready: true, Summary: "instance i-alpha: passing health checks"},
		{ServiceID: "srv-beta", ServiceName: "api-beta", Healthy: 0, Total: 1, Summary: "instance i-beta: health checks pending"},
	})
	now = now.Add(30 * time.Second)
	r.UpdateServiceBootstrapWatch([]deployment.ServiceBootstrapStatus{
		{ServiceID: "srv-alpha", ServiceName: "api-alpha", Healthy: 1, Total: 1, Ready: true, Summary: "instance i-alpha: passing health checks"},
		{ServiceID: "srv-beta", ServiceName: "api-beta", Healthy: 1, Total: 1, Ready: true, Summary: "instance i-beta: passing health checks"},
	})
	r.EndServiceBootstrapWatch()

	got := buf.String()
	if strings.Count(got, "Starting service") != 1 {
		t.Fatalf("expected one collective bootstrap watch:\n%s", got)
	}
	clioutput.AssertGolden(t, "multi_service_collective_bootstrap", got)
}

func multiResourcePlanImage(id, name, modelID, fingerprint string) plan.Image {
	return plan.Image{
		Component:    plan.Component{ID: id, Name: name, OnDeploy: common.ActionCreate},
		ModelID:      modelID,
		InstanceType: "g5.xlarge",
		Resolved: &plan.ImageResolution{
			Runtime:      plan.ImageRuntimeSnapshot{Type: plan.RuntimeTypeVLLM, Digest: "sha256:runtime"},
			Architecture: "x86_64",
			Accelerator:  plan.ImageAcceleratorNVIDIA,
			Fingerprint:  fingerprint,
		},
	}
}

func multiResourceReadyFoundation() types.NetworkState {
	return types.NetworkState{
		Status: state.NetworkStatusFoundationReady,
		AWS: &types.NetworkStateAWS{Foundation: types.NetworkStateAWSFoundation{
			Readiness: types.NetworkStateAWSFoundationReadiness{PublicRouting: state.PublicRoutingReady},
			Subnets:   []types.NetworkStateAWSSubnet{{ID: "subnet-public", Public: true}},
		}},
	}
}

func multiResourceImageIdentities(images []state.Image) []string {
	identities := make([]string, 0, len(images))
	for _, image := range images {
		workerID := ""
		if image.Build.Worker != nil {
			workerID = image.Build.Worker.InstanceID
		}
		identities = append(identities, strings.Join([]string{image.ID, image.Build.TaskID, workerID}, "|"))
	}
	return identities
}

func multiResourceBuildingImage(id, name, taskID, workerID string, checklist []common.ImageBuildStepProgress, step int) state.Image {
	return state.Image{
		Component: state.ComponentIDName(id, name),
		Status:    state.ImageStatusBuilding,
		Build: state.ImageBuild{
			Status: common.StagingTaskStatusRunning,
			TaskID: taskID,
			Worker: &common.StagingWorkerSnapshot{
				ID:         id,
				InstanceID: workerID,
				Status:     common.StagingWorkerStatusRunning,
			},
			Progress: common.StagingProgress{Step: step, Steps: 12, Checklist: checklist},
		},
	}
}
