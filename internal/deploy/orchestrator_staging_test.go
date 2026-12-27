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
	"context"
	"errors"
	"lvx-deploy/internal/deploy/render"
	"strings"
	"testing"
	"time"

	"lvx-deploy/internal/planner"
	"lvx-deploy/internal/repository"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

type imageBuildLaunchFailProvider struct {
	stubCloudProvider
}

func (imageBuildLaunchFailProvider) EnsureImageBuilds(
	_ context.Context, _, _, _ string,
	_ []plan.Image, _ []state.Image, _ []state.Model, _ *state.WorkerInfra, _ *ImageBuildOptions,
) ([]state.Image, *state.WorkerInfra, error) {
	return []state.Image{{
		Component: state.Component{ID: "img-test1234", Name: "img"},
		Status:    state.ImageStatusError,
		Build: state.ImageBuild{
			Status: common.StagingTaskStatusFailed,
			Error:  &common.StagingError{Message: "RunInstances failed: capacity", Retryable: true},
		},
	}}, &state.WorkerInfra{IAMRoleName: "build-role", InstanceProfileName: "build-profile", SGID: "sg-build"}, errors.New("failed to launch build worker for img-test1234: capacity")
}

func TestStagingRequiresNetworkFoundation_ProjectDeletePending(t *testing.T) {
	o := &Orchestrator{
		Project: &types.Project{
			OnDeploy: common.ActionDelete,
			Network: &types.Network{
				Plan: types.NetworkConfig{
					Foundation: types.NetworkFoundationConfig{
						Enabled:   true,
						CIDR:      "10.77.0.0/16",
						ZoneCount: 2,
					},
				},
			},
		},
	}
	if !o.projectDeletePending() {
		t.Fatal("expected project delete pending")
	}
	if o.stagingRequiresNetworkFoundation() {
		t.Fatal("expected staging skipped while project delete is pending")
	}
}

func TestStagingRequiresNetworkFoundation_DeletePending(t *testing.T) {
	o := &Orchestrator{
		Project: &types.Project{
			Network: &types.Network{
				Plan: types.NetworkConfig{
					Foundation: types.NetworkFoundationConfig{
						Enabled:  true,
						OnDeploy: common.ActionDelete,
						CIDR:     "10.77.0.0/16",
					},
				},
			},
		},
	}
	if o.stagingRequiresNetworkFoundation() {
		t.Fatal("expected staging skipped while foundation delete is pending")
	}
}

func TestStagingRequiresNetworkFoundation_AfterDeleteSuccess(t *testing.T) {
	o := &Orchestrator{
		Project: &types.Project{
			Network: &types.Network{
				Plan: types.NetworkConfig{
					Foundation: types.NetworkFoundationConfig{
						Enabled:   false,
						CIDR:      "10.77.0.0/16",
						ZoneCount: 2,
					},
				},
			},
		},
	}
	if o.stagingRequiresNetworkFoundation() {
		t.Fatal("expected staging skipped when foundation is disabled after delete")
	}
}

func TestStagingRequiresNetworkFoundation_EnabledFoundation(t *testing.T) {
	o := &Orchestrator{
		Project: &types.Project{
			Network: &types.Network{
				Plan: types.NetworkConfig{
					Foundation: types.NetworkFoundationConfig{
						Enabled:   true,
						CIDR:      "10.77.0.0/16",
						ZoneCount: 2,
					},
				},
			},
		},
	}
	if !o.stagingRequiresNetworkFoundation() {
		t.Fatal("expected staging allowed when foundation is desired")
	}
}

func TestUpdatePlanAfterNetworkDeleteSuccess_SkipsStaging(t *testing.T) {
	o := &Orchestrator{
		Project: &types.Project{
			Network: &types.Network{
				Plan: types.NetworkConfig{
					Foundation: types.NetworkFoundationConfig{
						Enabled:  true,
						OnDeploy: common.ActionDelete,
						CIDR:     "10.77.0.0/16",
					},
				},
			},
		},
	}

	if !o.networkFoundationDeletePending() {
		t.Fatal("expected delete pending before success handler")
	}
	if o.stagingRequiresNetworkFoundation() {
		t.Fatal("expected staging skipped while delete is pending")
	}

	o.updatePlanAfterNetworkDeleteSuccess()

	if o.networkFoundationDeletePending() {
		t.Fatal("expected on_deploy cleared after delete success")
	}
	if o.stagingRequiresNetworkFoundation() {
		t.Fatal("expected staging skipped after delete success clears foundation intent")
	}
}

func TestDeployStagingWorkers_ErrorsWhenFoundationDisabled(t *testing.T) {
	o := &Orchestrator{
		Project: &types.Project{
			Network: &types.Network{
				Plan: types.NetworkConfig{
					Foundation: types.NetworkFoundationConfig{
						Enabled:   false,
						CIDR:      "10.77.0.0/16",
						ZoneCount: 2,
					},
				},
			},
		},
		ExecutionPlan: &planner.ExecutionPlan{
			Diff: &planner.DiffResult{
				Models: planner.ModelDiff{
					ToStage: []plan.Model{{Component: plan.Component{ID: "mdl-test1234"}}},
				},
			},
		},
	}

	err := o.deployStagingWorkers(context.Background())
	if err == nil || !strings.Contains(err.Error(), "network foundation is not enabled") {
		t.Fatalf("got %v", err)
	}
	err = o.deployModelStaging(context.Background())
	if err == nil || !strings.Contains(err.Error(), "before staging models") {
		t.Fatalf("watch phase got %v", err)
	}
}

func TestDeployStagingWorkers_SkipsWhenFoundationDeletePending(t *testing.T) {
	o := &Orchestrator{
		Project: &types.Project{
			Network: &types.Network{
				Plan: types.NetworkConfig{
					Foundation: types.NetworkFoundationConfig{
						Enabled:  true,
						OnDeploy: common.ActionDelete,
						CIDR:     "10.77.0.0/16",
					},
				},
			},
		},
	}

	if err := o.deployStagingWorkers(context.Background()); err != nil {
		t.Fatalf("expected staging skipped during foundation delete, got %v", err)
	}
	if err := o.deployImageBuildWorkers(context.Background()); err != nil {
		t.Fatalf("expected image build skipped during foundation delete, got %v", err)
	}
}

func TestImageBuildWatchTerminalResult(t *testing.T) {
	images := []plan.Image{{Component: plan.ComponentID("img-a")}, {Component: plan.ComponentID("img-b")}}
	stateImages := []state.Image{
		{Component: state.ComponentID("img-a"), Status: state.ImageStatusReady},
		{Component: state.ComponentID("img-b"), Status: state.ImageStatusBuilding},
	}
	result, terminal := imageBuildWatchTerminalResult(stateImages, images)
	if terminal || result.Outcome != imageBuildWatchNoop || result.Succeeded != 1 || result.Pending != 1 {
		t.Fatalf("building result=%+v terminal=%v", result, terminal)
	}

	stateImages[1].Status = state.ImageStatusError
	result, terminal = imageBuildWatchTerminalResult(stateImages, images)
	if !terminal || result.Outcome != imageBuildWatchPartiallyFailed || result.Succeeded != 1 || result.Failed != 1 {
		t.Fatalf("mixed result=%+v terminal=%v", result, terminal)
	}

	stateImages[0].Status = state.ImageStatusError
	result, terminal = imageBuildWatchTerminalResult(stateImages, images)
	if !terminal || result.Outcome != imageBuildWatchFailed || result.Failed != 2 {
		t.Fatalf("failed result=%+v terminal=%v", result, terminal)
	}

	stateImages[0].Status = state.ImageStatusReady
	stateImages[1].Status = state.ImageStatusReady
	result, terminal = imageBuildWatchTerminalResult(stateImages, images)
	if !terminal || result.Outcome != imageBuildWatchSucceeded || result.Succeeded != 2 {
		t.Fatalf("success result=%+v terminal=%v", result, terminal)
	}
}

func TestPersistImageBuildWatchResult_FailurePersistsAndStopsDeployment(t *testing.T) {
	t.Chdir(t.TempDir())

	r, buf := testRenderer(false)
	r.Header()
	failedImage := state.Image{
		Component: state.ComponentIDName("img-test1234", "failed-image"),
		Status:    state.ImageStatusError,
		Build: state.ImageBuild{
			Status: common.StagingTaskStatusFailed,
			Error: &common.StagingError{
				Code:    "image_build.container_exited",
				Summary: "inference container exited before becoming healthy",
			},
		},
	}
	o := &Orchestrator{
		Project:      &types.Project{ID: "prj-test1234"},
		StateProject: testObserved(&types.Project{ID: "prj-test1234", Assets: types.ProjectAssets{StateImages: []state.Image{failedImage}}}),
		renderer:     r,
	}
	attachTestWorkspace(o, nil)

	err := o.persistImageBuildWatchResult(imageBuildWatchResult{
		Outcome: imageBuildWatchFailed,
		Failed:  1,
	})
	var buildErr *ImageBuildFailureError
	if !errors.As(err, &buildErr) {
		t.Fatalf("error = %v, want ImageBuildFailureError", err)
	}
	if buildErr.Failed != 1 || buildErr.Succeeded != 0 {
		t.Fatalf("typed error = %+v", buildErr)
	}
	if r.FooterActive() {
		t.Fatal("failed deployment footer must be inactive")
	}
	if strings.Contains(buf.String(), "Deployment complete") {
		t.Fatalf("failed build must not claim deployment completion:\n%s", buf.String())
	}

	sp, readErr := repository.New().ReadState()
	if readErr != nil {
		t.Fatal(readErr)
	}
	if len(sp.Images) != 1 || sp.Images[0].Status != state.ImageStatusError {
		t.Fatalf("persisted images = %+v", sp.Images)
	}
	if sp.Images[0].Build.Error == nil || sp.Images[0].Build.Error.Code != "image_build.container_exited" {
		t.Fatalf("persisted build error = %+v", sp.Images[0].Build.Error)
	}
}

func TestModelStagingTerminalCancellationStopsDeployment(t *testing.T) {
	r, buf := testRenderer(false)
	r.Header()
	o := &Orchestrator{renderer: r}
	queue := &common.StagingQueue{Tasks: []common.StagingTask{{
		ModelID: "mdl-test1234",
		Status:  common.StagingTaskStatusCancelled,
	}}}
	models := []plan.Model{{Component: plan.ComponentIDName("mdl-test1234", "test-model")}}

	failed, err := o.watchModelStagingQueue(context.Background(), stubCloudProvider{}, "bucket", "subnet-1", models, queue)
	if err != nil {
		t.Fatal(err)
	}
	if failed != 1 {
		t.Fatalf("failed tasks = %d, want 1", failed)
	}
	if !strings.Contains(buf.String(), "Some staging tasks failed") {
		t.Fatalf("missing failure summary:\n%s", buf.String())
	}
}

func TestPersistModelStagingWatchFailurePersistsAndStopsDeployment(t *testing.T) {
	t.Chdir(t.TempDir())

	r, buf := testRenderer(false)
	r.Header()
	o := &Orchestrator{
		Project:      &types.Project{ID: "prj-test1234"},
		StateProject: testObserved(&types.Project{ID: "prj-test1234"}),
		renderer:     r,
	}
	attachTestWorkspace(o, nil)

	err := o.persistModelStagingWatchFailure(1)
	var stagingErr *ModelStagingFailureError
	if !errors.As(err, &stagingErr) {
		t.Fatalf("error = %v, want ModelStagingFailureError", err)
	}
	if stagingErr.Failed != 1 {
		t.Fatalf("typed error = %+v", stagingErr)
	}
	if r.FooterActive() {
		t.Fatal("failed deployment footer must be inactive")
	}
	if strings.Contains(buf.String(), "Deployment complete") {
		t.Fatalf("failed staging must not claim deployment completion:\n%s", buf.String())
	}
}

func TestPersistImageBuildWatchResult_DetachRemainsSuccessful(t *testing.T) {
	t.Chdir(t.TempDir())

	r, _ := testRenderer(false)
	r.Header()
	o := &Orchestrator{
		Project: &types.Project{ID: "prj-test1234"},
		StateProject: testObserved(&types.Project{ID: "prj-test1234", Assets: types.ProjectAssets{StateImages: []state.Image{{
			Component: state.ComponentIDName("img-test1234", "building-image"),
			Status:    state.ImageStatusBuilding,
		}}}}),
		renderer: r,
	}
	attachTestWorkspace(o, nil)

	err := o.persistImageBuildWatchResult(imageBuildWatchResult{
		Outcome: imageBuildWatchDetached,
		Pending: 1,
	})
	if err != nil {
		t.Fatalf("detach result returned error: %v", err)
	}
	if !r.FooterActive() {
		t.Fatal("detach result must not end the deploy as failed")
	}
	r.EndFailedDeployment()
}

func TestImageBuildFailureErrorSummary(t *testing.T) {
	tests := []struct {
		name string
		err  *ImageBuildFailureError
		want string
	}{
		{name: "one failed", err: &ImageBuildFailureError{Failed: 1}, want: "image build failed"},
		{name: "all failed", err: &ImageBuildFailureError{Failed: 2}, want: "2 image builds failed"},
		{name: "partial", err: &ImageBuildFailureError{Succeeded: 1, Failed: 1}, want: "1 of 2 image builds failed"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.err.Error(); got != tt.want {
				t.Fatalf("Error() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestWatchImageBuilds_ContextOutcomes(t *testing.T) {
	origTTY := StdinIsTerminal
	StdinIsTerminal = func() bool { return false }
	t.Cleanup(func() { StdinIsTerminal = origTTY })

	image := plan.Image{Component: plan.ComponentIDName("img-a", "alpha")}
	building := []state.Image{{
		Component: state.ComponentIDName("img-a", "alpha"),
		Status:    state.ImageStatusBuilding,
		Build:     state.ImageBuild{Status: common.StagingTaskStatusRunning},
	}}

	t.Run("deadline is interrupted", func(t *testing.T) {
		r, buf := testRenderer(false)
		o := &Orchestrator{renderer: r,
			StateProject: testObserved(&types.Project{Assets: types.ProjectAssets{StateImages: building}})}
		attachTestWorkspace(o, nil)
		ctx, cancel := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
		defer cancel()

		result, err := o.watchImageBuilds(ctx, nil, "", "", "", []plan.Image{image})
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("error=%v", err)
		}
		if result.Outcome != imageBuildWatchInterrupted || result.Pending != 1 {
			t.Fatalf("result=%+v", result)
		}
		if strings.Contains(buf.String(), "Image build complete") {
			t.Fatalf("interrupted watch must not claim completion:\n%s", buf.String())
		}
	})

	t.Run("cancel is detach", func(t *testing.T) {
		r, _ := testRenderer(false)
		o := &Orchestrator{renderer: r,
			StateProject: testObserved(&types.Project{Assets: types.ProjectAssets{StateImages: building}})}
		attachTestWorkspace(o, nil)
		ctx, cancel := context.WithCancel(context.Background())
		cancel()

		result, err := o.watchImageBuilds(ctx, nil, "", "", "", []plan.Image{image})
		if err != nil {
			t.Fatal(err)
		}
		if result.Outcome != imageBuildWatchDetached || result.Pending != 1 {
			t.Fatalf("result=%+v", result)
		}
		if !o.DeployWatchDetached() {
			t.Fatal("expected renderer to record detach")
		}
	})
}

func TestDeployImageBuildWorkers_PersistsStateOnLaunchFailure(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)

	repo := repository.New()
	if err := repo.WriteState(state.Project{
		ID: "prj-test1234",
		Provider: state.ProjectProvider{
			AWS: &state.ProviderAWS{
				Region:  "us-west-2",
				Storage: state.Storage{BucketName: "bucket"},
			},
		},
	}); err != nil {
		t.Fatal(err)
	}

	netState := types.NetworkState{
		Status: state.NetworkStatusFoundationReady,
		AWS: &types.NetworkStateAWS{
			Foundation: types.NetworkStateAWSFoundation{
				Readiness: types.NetworkStateAWSFoundationReadiness{
					PublicRouting: state.PublicRoutingReady,
				},
				Subnets: []types.NetworkStateAWSSubnet{{ID: "subnet-1", Public: true}},
			},
		},
	}

	planImg := plan.Image{
		Component: plan.Component{ID: "img-test1234", Name: "img", OnDeploy: common.ActionCreate},
		ModelID:   "mdl-test1234",
		Resolved: &plan.ImageResolution{
			Model: plan.ImageModelSnapshot{
				Source: common.ModelSource{
					Type: common.ModelSourceTypeHuggingFace,
					HuggingFace: &common.ModelSourceHuggingFace{
						RepoID:   "org/model",
						Revision: "main",
					},
				},
			},
			Runtime:     plan.ImageRuntimeSnapshot{Digest: "sha256:abc"},
			Fingerprint: "sha256:fp",
		},
	}

	o := &Orchestrator{
		Project: &types.Project{
			ID: "prj-test1234",
			Assets: types.ProjectAssets{
				Images: []plan.Image{planImg},
			},
			Network: &types.Network{
				Plan: types.NetworkConfig{
					Foundation: types.NetworkFoundationConfig{
						Enabled:   true,
						CIDR:      "10.77.0.0/16",
						ZoneCount: 2,
					},
				},
				State: netState,
			},
		},
		StateProject: testObserved(&types.Project{
			ID: "prj-test1234",
			StateProvider: state.ProjectProvider{
				AWS: &state.ProviderAWS{
					Region:  "us-west-2",
					Storage: state.Storage{BucketName: "bucket"},
				},
			},
			Network: &types.Network{State: netState},
		}),
		Providers: map[common.Provider]CloudProvider{
			common.ProviderAWS: imageBuildLaunchFailProvider{},
		},
		renderer: render.NewRenderer(),
	}
	attachTestWorkspace(o, nil)

	if err := o.deployImageBuildWorkers(context.Background()); err == nil {
		t.Fatal("expected launch failure")
	}

	sp, err := repo.ReadState()
	if err != nil {
		t.Fatal(err)
	}
	if len(sp.Images) != 1 {
		t.Fatalf("images len = %d, want 1", len(sp.Images))
	}
	if sp.Images[0].Status != state.ImageStatusError {
		t.Fatalf("image status = %q, want ERROR", sp.Images[0].Status)
	}
	if sp.Images[0].Build.Error == nil || sp.Images[0].Build.Error.Message == "" {
		t.Fatalf("expected build error on state image: %+v", sp.Images[0].Build)
	}
	if sp.Provider.AWS == nil || sp.Provider.AWS.ImageBuildWorkerInfra.IAMRoleName != "build-role" || sp.Provider.AWS.ImageBuildWorkerInfra.InstanceProfileName != "build-profile" {
		t.Fatalf("expected partial worker infrastructure in persisted state: %+v", sp.Provider.AWS)
	}
}
