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

type inflightPollRecorder struct {
	stubCloudProvider
	imageBuildCalls int
	imageLaunch     []bool
	stagingCalls    int
	stagingLaunch   []bool
}

func (p *inflightPollRecorder) EnsureImageBuilds(_ context.Context, _, _, _ string, _ []plan.Image, _ []state.Image, _ []state.Model, _ *state.WorkerInfra, opts *ImageBuildOptions) ([]state.Image, *state.WorkerInfra, error) {
	p.imageBuildCalls++
	if opts != nil {
		p.imageLaunch = append(p.imageLaunch, opts.LaunchWorkers)
	}
	return nil, nil, nil
}

func (p *inflightPollRecorder) EnsureModelStagingQueue(_ context.Context, _, _ string, _ []plan.Model, _ []state.Model, _ *state.WorkerInfra, opts *StagingQueueOptions) (*common.StagingQueue, *state.WorkerInfra, error) {
	p.stagingCalls++
	if opts != nil {
		p.stagingLaunch = append(p.stagingLaunch, opts.LaunchWorker)
	}
	return nil, nil, nil
}

func TestReconcileInFlight_PollsWithoutLaunchingWorkers(t *testing.T) {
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
		Project: &types.Project{
			Assets: types.ProjectAssets{
				Images:      []plan.Image{{Component: plan.Component{ID: "img-11111111"}}},
				StateImages: []state.Image{runningImageBuild("img-11111111")},
				StateModels: []state.Model{{
					Component: state.ComponentID("mdl-22222222"),
					Status:    state.ModelStatusStaging,
					Staging: state.ModelStaging{
						Status: common.StagingTaskStatusRunning,
					},
				}},
				Models: []plan.Model{{Component: plan.Component{ID: "mdl-22222222"}}},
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
				AWS: &state.ProviderAWS{
					Storage: state.Storage{BucketName: "bucket"},
				},
			},
			Network: &types.Network{
				State: netState,
			},
			Assets: types.ProjectAssets{StateImages: []state.Image{runningImageBuild("img-11111111")}, StateModels: []state.Model{{
				Component: state.ComponentID("mdl-22222222"),
				Status:    state.ModelStatusStaging,
				Staging: state.ModelStaging{
					Status: common.StagingTaskStatusRunning,
				},
			}}}}),
		Providers: map[common.Provider]CloudProvider{
			common.ProviderAWS: rec,
		},
		journal:  NewJournalWriter(&state.Project{}),
		renderer: render.NewRenderer(),
	}
	attachTestWorkspace(o, nil)

	if err := ReconcileInFlight(context.Background(), o); err != nil {
		t.Fatal(err)
	}
	if rec.imageBuildCalls != 1 {
		t.Fatalf("EnsureImageBuilds calls = %d, want 1", rec.imageBuildCalls)
	}
	if len(rec.imageLaunch) != 1 || rec.imageLaunch[0] {
		t.Fatalf("image LaunchWorkers = %v, want [false]", rec.imageLaunch)
	}
	if rec.stagingCalls != 1 {
		t.Fatalf("EnsureModelStagingQueue calls = %d, want 1", rec.stagingCalls)
	}
	if len(rec.stagingLaunch) != 1 || rec.stagingLaunch[0] {
		t.Fatalf("staging LaunchWorker = %v, want [false]", rec.stagingLaunch)
	}
}
