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

package readiness

import (
	"testing"

	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

func TestImageBuildModelReadyFromState(t *testing.T) {
	t.Parallel()

	img := plan.Image{
		ModelID: "mdl-abc12345",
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
		},
	}
	stateModels := []state.Model{{
		Component: state.Component{ID: "mdl-abc12345"},
		Status:    state.ModelStatusReady,
	}}
	if !ImageBuildModelReady(img, stateModels) {
		t.Fatal("expected ready from state model")
	}
}

func TestImageBuildModelReadyFromHFMetadata(t *testing.T) {
	t.Parallel()

	img := plan.Image{
		ModelID: "mdl-abc12345",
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
		},
	}
	if !ImageBuildModelReady(img, nil) {
		t.Fatal("expected ready from HF metadata without state model")
	}
}

func TestImageBuildRuntimeReadyEmbedded(t *testing.T) {
	t.Parallel()

	img := plan.Image{
		Resolved: &plan.ImageResolution{
			Runtime: plan.ImageRuntimeSnapshot{Digest: "sha256:abc"},
		},
	}
	if !ImageBuildRuntimeReady(img) {
		t.Fatal("expected ready from embedded runtime digest")
	}
}

func TestModelCoveredByImageBuild(t *testing.T) {
	t.Parallel()

	pm := plan.Model{Component: plan.Component{ID: "mdl-abc12345"}}
	images := []plan.Image{{
		ModelID: "mdl-abc12345",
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
		},
	}}
	if !ModelCoveredByImageBuild(pm, images, nil, nil) {
		t.Fatal("expected model covered by image build")
	}

	stateModels := []state.Model{{
		Component: state.Component{ID: "mdl-abc12345"},
		Status:    state.ModelStatusReady,
	}}
	if ModelCoveredByImageBuild(pm, images, stateModels, nil) {
		t.Fatal("ready model should not be covered")
	}

	stateImages := []state.Image{{
		Component: state.Component{ID: "img-abc12345"},
		Status:    state.ImageStatusReady,
	}}
	images[0].ID = "img-abc12345"
	if ModelCoveredByImageBuild(pm, images, nil, stateImages) {
		t.Fatal("settled ready image should not cover an unready model")
	}
}
