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
	"io"
	"lvx-deploy/internal/deploy/deployment"
	"lvx-deploy/internal/deploy/render"
	"testing"

	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

type recordingDeleteProvider struct {
	stubCloudProvider
	modelDeletes   int
	runtimeDeletes int
	imageDeletes   int
	skippedModelS3 bool
}

func (p *recordingDeleteProvider) DeleteModel(_ context.Context, _ state.Model, _ string, observer ModelDeleteStepObserver) error {
	p.modelDeletes++
	_ = observer(deployment.StepEvent{
		StepKey: types.StepAWSModelDeleteStart, StepName: "start", Status: state.StatusRunning,
	})
	status := state.StatusSuccess
	if p.skippedModelS3 {
		status = state.StatusSkipped
	}
	_ = observer(deployment.StepEvent{
		StepKey: types.StepAWSModelS3Delete, StepName: "s3", Status: status,
	})
	_ = observer(deployment.StepEvent{
		StepKey: types.StepAWSModelDeleteComplete, StepName: "complete", Status: state.StatusSuccess,
	})
	return nil
}

func (p *recordingDeleteProvider) DeleteImage(_ context.Context, _ state.Image, _, _ string, observer ImageDeleteStepObserver) error {
	p.imageDeletes++
	_ = observer(deployment.StepEvent{
		StepKey: types.StepAWSImageDeleteStart, StepName: "start", Status: state.StatusRunning,
	})
	_ = observer(deployment.StepEvent{
		StepKey: types.StepAWSImageDeregisterAMI, StepName: "ami", Status: state.StatusSkipped,
	})
	_ = observer(deployment.StepEvent{
		StepKey: types.StepAWSImageS3Purge, StepName: "s3", Status: state.StatusSuccess,
	})
	_ = observer(deployment.StepEvent{
		StepKey: types.StepAWSImageDeleteComplete, StepName: "complete", Status: state.StatusSuccess,
	})
	return nil
}

func TestDeleteModelsJournalsAndRemoves(t *testing.T) {
	t.Chdir(t.TempDir())
	provider := &recordingDeleteProvider{skippedModelS3: true}
	o := &Orchestrator{
		Project: &types.Project{
			Assets: types.ProjectAssets{
				Models: []plan.Model{{
					Component: plan.Component{ID: "mdl-1", Name: "m", OnDeploy: common.ActionDelete},
				}},
			},
		},
		StateProject: testObserved(&types.Project{
			StateProvider: state.ProjectProvider{
				AWS: &state.ProviderAWS{
					Storage: state.Storage{BucketName: "bucket"},
				},
			},
			Assets: types.ProjectAssets{StateModels: []state.Model{{Component: state.ComponentIDName("mdl-1", "m")}}}}),
		Providers: map[common.Provider]CloudProvider{common.ProviderAWS: provider},
		renderer:  render.NewRendererWithWriter(io.Discard),
	}
	attachTestWorkspace(o, nil)

	if err := o.deleteModels(context.Background()); err != nil {
		t.Fatalf("deleteModels: %v", err)
	}
	if provider.modelDeletes != 1 {
		t.Fatalf("modelDeletes = %d", provider.modelDeletes)
	}
	if len(o.StateProject.Models) != 0 {
		t.Fatalf("expected state model removed, got %d", len(o.StateProject.Models))
	}
	if len(o.Project.Assets.Models) != 0 {
		t.Fatalf("expected plan model removed, got %d", len(o.Project.Assets.Models))
	}
}

func TestDeleteImagesIncludesS3PurgeInJournaledDelete(t *testing.T) {
	t.Chdir(t.TempDir())
	provider := &recordingDeleteProvider{}
	o := &Orchestrator{
		Project: &types.Project{
			Assets: types.ProjectAssets{
				Images: []plan.Image{{
					Component: plan.Component{ID: "img-1", Name: "i", OnDeploy: common.ActionDelete},
				}},
			},
			Provider: plan.Provider{AWS: &plan.ProviderAWS{Region: "us-west-2"}},
		},
		StateProject: testObserved(&types.Project{
			StateProvider: state.ProjectProvider{
				AWS: &state.ProviderAWS{
					Region:  "us-west-2",
					Storage: state.Storage{BucketName: "bucket"},
				},
			},
			Assets: types.ProjectAssets{StateImages: []state.Image{{Component: state.ComponentIDName("img-1", "i")}}}}),
		Providers: map[common.Provider]CloudProvider{common.ProviderAWS: provider},
		renderer:  render.NewRendererWithWriter(io.Discard),
	}
	attachTestWorkspace(o, nil)

	if err := o.deleteImages(context.Background(), nil); err != nil {
		t.Fatalf("deleteImages: %v", err)
	}
	if provider.imageDeletes != 1 {
		t.Fatalf("imageDeletes = %d", provider.imageDeletes)
	}
	if len(o.StateProject.Images) != 0 {
		t.Fatalf("expected state image removed")
	}
}
