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
	"lvx-deploy/internal/deploy/render"
	"testing"

	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

func runningImageBuild(id string) state.Image {
	return state.Image{
		Component: state.ComponentID(id),
		Status:    state.ImageStatusBuilding,
		Build: state.ImageBuild{
			Status: common.StagingTaskStatusRunning,
			Worker: &common.StagingWorkerSnapshot{
				InstanceID: "i-build",
				Status:     common.StagingWorkerStatusRunning,
			},
		},
	}
}

func TestShouldSkipImageBuildWorkerPhase(t *testing.T) {
	base := &Orchestrator{
		ResumeMode: true,
		Project: &types.Project{
			Assets: types.ProjectAssets{
				Images: []plan.Image{{Component: plan.Component{ID: "img-11111111"}}},
			},
		},
		StateProject: testObserved(&types.Project{Assets: types.ProjectAssets{StateImages: []state.Image{runningImageBuild("img-11111111")}}}),
	}
	attachTestWorkspace(base, nil)

	if !base.shouldSkipImageBuildWorkerPhase() {
		t.Fatal("expected skip when resume and image already building")
	}

	base.ResumeMode = false
	if base.shouldSkipImageBuildWorkerPhase() {
		t.Fatal("expected no skip in apply mode")
	}
}

func TestShouldSkipModelStagingWorkerPhase(t *testing.T) {
	o := &Orchestrator{
		ResumeMode: true,
		StateProject: testObserved(&types.Project{
			StateProvider: state.ProjectProvider{
				AWS: &state.ProviderAWS{
					TempEC2Workers: state.StagingWorkers{
						ModelStaging: common.StagingQueue{
							Worker: &common.StagingWorkerSnapshot{
								InstanceID: "i-123",
								Status:     common.StagingWorkerStatusRunning,
							},
						},
					},
				},
			},
		}),
	}
	attachTestWorkspace(o, nil)
	if !o.shouldSkipModelStagingWorkerPhase() {
		t.Fatal("expected skip when staging worker is active")
	}
	o.ResumeMode = false
	if o.shouldSkipModelStagingWorkerPhase() {
		t.Fatal("expected no skip in apply mode")
	}
}

func TestCollectImagesForBuildWatch_ResumeUsesInFlightState(t *testing.T) {
	o := &Orchestrator{
		ResumeMode: true,
		Project: &types.Project{
			Assets: types.ProjectAssets{
				Images: []plan.Image{{
					Component: plan.Component{ID: "img-11111111", Name: "tiny"},
				}},
				StateImages: []state.Image{runningImageBuild("img-11111111")},
			},
		},
		StateProject: testObserved(&types.Project{Assets: types.ProjectAssets{StateImages: []state.Image{runningImageBuild("img-11111111")}}}),
	}
	attachTestWorkspace(o, nil)
	images := collectImagesForBuildWatch(o)
	if len(images) != 1 || images[0].ID != "img-11111111" {
		t.Fatalf("images = %+v", images)
	}
}

func TestCollectModelsForStagingWatch_ResumeUsesState(t *testing.T) {
	o := &Orchestrator{
		ResumeMode: true,
		Project: &types.Project{
			Assets: types.ProjectAssets{
				Models: []plan.Model{{
					Component: plan.Component{ID: "mdl-22222222", Name: "hf"},
				}},
			},
		},
		StateProject: testObserved(&types.Project{Assets: types.ProjectAssets{StateModels: []state.Model{{
			Component: state.ComponentID("mdl-22222222"),
			Status:    state.ModelStatusStaging,
			Staging: state.ModelStaging{
				Status: common.StagingTaskStatusRunning,
			},
		}}}}),
	}
	attachTestWorkspace(o, nil)
	models := collectModelsForStagingWatch(o)
	if len(models) != 1 || models[0].ID != "mdl-22222222" {
		t.Fatalf("models = %+v", models)
	}
}

func TestDeployImageBuildWorkers_SkipsProviderWhenResumeAndBuilding(t *testing.T) {
	rec := &inflightPollRecorder{}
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
	o := &Orchestrator{
		ResumeMode: true,
		Project: &types.Project{
			Assets: types.ProjectAssets{
				Images: []plan.Image{{Component: plan.Component{ID: "img-11111111"}}},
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
			StateProvider: state.ProjectProvider{
				AWS: &state.ProviderAWS{Storage: state.Storage{BucketName: "bucket"}},
			},
			Network: &types.Network{State: netState},
			Assets:  types.ProjectAssets{StateImages: []state.Image{runningImageBuild("img-11111111")}}}),
		Providers: map[common.Provider]CloudProvider{common.ProviderAWS: rec},
		renderer:  render.NewRenderer(),
	}
	attachTestWorkspace(o, nil)

	if err := o.deployImageBuildWorkers(context.Background()); err != nil {
		t.Fatal(err)
	}
	if rec.imageBuildCalls != 0 {
		t.Fatalf("EnsureImageBuilds calls = %d, want 0 (worker phase skipped)", rec.imageBuildCalls)
	}
}
