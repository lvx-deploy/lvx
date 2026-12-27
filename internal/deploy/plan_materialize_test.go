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
	"testing"
	"time"

	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

func testHFImageModelSnapshot(ref, repoID, revision string) plan.ImageModelSnapshot {
	return plan.ImageModelSnapshot{
		Ref: ref,
		Source: common.ModelSource{
			Type: common.ModelSourceTypeHuggingFace,
			HuggingFace: &common.ModelSourceHuggingFace{
				RepoID:   repoID,
				Revision: revision,
			},
		},
	}
}

func TestMaterializePlanModelsFromImageBuild_AddsReadyModel(t *testing.T) {
	completed := time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC)
	images := []plan.Image{{
		Component: plan.ComponentID("img-abc12345"),
		ModelID:   "mdl-ephemeral",
		Resolved: &plan.ImageResolution{
			Model: testHFImageModelSnapshot(
				"TinyLlama/TinyLlama-1.1B-Chat-v1.0",
				"TinyLlama/TinyLlama-1.1B-Chat-v1.0",
				"abc1234567890abcdef1234567890abcdef12345678",
			),
			Runtime: plan.ImageRuntimeSnapshot{Digest: "sha256:runtime"},
		},
	}}
	stateModels := []state.Model{{
		Component: state.ComponentID("mdl-ephemeral"),
		Status:    state.ModelStatusReady,
		Source:    images[0].Resolved.Model.Source,
		Staging: state.ModelStaging{
			CompletedAt: &completed,
		},
	}}

	before := time.Now().UTC()
	models, changed := MaterializePlanModelsFromImageBuild(nil, stateModels, images)
	after := time.Now().UTC()
	if !changed || len(models) != 1 {
		t.Fatalf("models = %+v changed = %v", models, changed)
	}
	if models[0].ID != "mdl-ephemeral" {
		t.Fatalf("id = %q", models[0].ID)
	}
	if models[0].Name != "" {
		t.Fatalf("name = %q, want empty (use ref for HF identity)", models[0].Name)
	}
	if models[0].Ref != "TinyLlama/TinyLlama-1.1B-Chat-v1.0" {
		t.Fatalf("ref = %q", models[0].Ref)
	}
	if models[0].OnDeploy != "" {
		t.Fatalf("on_deploy = %q, want empty", models[0].OnDeploy)
	}
	if created := models[0].Meta.CreatedAt; created.Before(before) || created.After(after) {
		t.Fatalf("created_at = %v, want time of plan materialization between %v and %v", created, before, after)
	}
	if models[0].Resolved == nil || models[0].Resolved.ResolvedAt != completed {
		t.Fatalf("resolved_at = %v", models[0].Resolved.ResolvedAt)
	}
}

func TestPlanModelFromImageBuildPreservesStateMeta(t *testing.T) {
	created := time.Date(2026, 2, 1, 12, 0, 0, 0, time.UTC)
	updated := created.Add(time.Hour)
	img := plan.Image{ModelID: "mdl-test", Resolved: &plan.ImageResolution{}}
	sm := state.Model{Component: state.Component{Meta: common.ComponentMeta{CreatedAt: created, UpdatedAt: &updated}}}

	got := planModelFromImageBuild(img, sm)
	if !got.Meta.CreatedAt.Equal(created) || got.Meta.UpdatedAt == nil || !got.Meta.UpdatedAt.Equal(updated) {
		t.Fatalf("meta = %+v, want existing creation and update times", got.Meta)
	}
}

func TestMaterializePlanModelsFromImageBuild_SkipsExistingPlanModel(t *testing.T) {
	images := []plan.Image{{
		ModelID: "mdl-existing",
		Resolved: &plan.ImageResolution{
			Model: testHFImageModelSnapshot("org/model", "org/model", "abc1234567890abcdef1234567890abcdef12345678"),
		},
	}}
	existing := []plan.Model{{Component: plan.ComponentID("mdl-existing")}}
	stateModels := []state.Model{{
		Component: state.ComponentID("mdl-existing"),
		Status:    state.ModelStatusReady,
	}}

	models, changed := MaterializePlanModelsFromImageBuild(existing, stateModels, images)
	if changed || len(models) != 1 {
		t.Fatalf("models = %+v changed = %v", models, changed)
	}
}

func TestMaterializePlanModelsFromImageBuild_SkipsUntilReady(t *testing.T) {
	images := []plan.Image{{
		ModelID: "mdl-pending",
		Resolved: &plan.ImageResolution{
			Model: testHFImageModelSnapshot("org/model", "org/model", "abc1234567890abcdef1234567890abcdef12345678"),
		},
	}}
	stateModels := []state.Model{{
		Component: state.ComponentID("mdl-pending"),
		Status:    state.ModelStatusStaging,
	}}

	models, changed := MaterializePlanModelsFromImageBuild(nil, stateModels, images)
	if changed || len(models) != 0 {
		t.Fatalf("models = %+v changed = %v", models, changed)
	}
}

func TestMaterializePlanModelsFromImageBuild_SkipsDeletedImage(t *testing.T) {
	images := []plan.Image{{
		Component: plan.Component{ID: "img-del", OnDeploy: common.ActionDelete},
		ModelID:   "mdl-ephemeral",
		Resolved: &plan.ImageResolution{
			Model: testHFImageModelSnapshot("org/model", "org/model", "abc1234567890abcdef1234567890abcdef12345678"),
		},
	}}
	stateModels := []state.Model{{
		Component: state.ComponentID("mdl-ephemeral"),
		Status:    state.ModelStatusReady,
	}}

	models, changed := MaterializePlanModelsFromImageBuild(nil, stateModels, images)
	if changed || len(models) != 0 {
		t.Fatalf("models = %+v changed = %v", models, changed)
	}
}

func TestClearStagedOnDeploy_MaterializesReadyIntegratedModel(t *testing.T) {
	planProj := &plan.Project{
		Images: []plan.Image{{
			Component: plan.ComponentID("img-abc12345"),
			ModelID:   "mdl-ephemeral",
			Resolved: &plan.ImageResolution{
				Model: testHFImageModelSnapshot("org/model", "org/model", "abc1234567890abcdef1234567890abcdef12345678"),
			},
		}},
	}
	stateProj := &state.Project{
		Models: []state.Model{{
			Component: state.ComponentID("mdl-ephemeral"),
			Status:    state.ModelStatusReady,
			Source:    planProj.Images[0].Resolved.Model.Source,
		}},
	}

	if !ClearStagedOnDeploy(planProj, stateProj) {
		t.Fatal("expected plan change")
	}
	if len(planProj.Models) != 1 || planProj.Models[0].ID != "mdl-ephemeral" {
		t.Fatalf("models = %+v", planProj.Models)
	}
	if planProj.Models[0].Name != "" {
		t.Fatalf("name = %q, want empty", planProj.Models[0].Name)
	}
}
