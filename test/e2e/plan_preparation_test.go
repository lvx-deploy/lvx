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
	"os"
	"path/filepath"
	"testing"
	"time"

	"lvx-deploy/internal/defaults"
	"lvx-deploy/internal/repository"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

func planPreparationFixture(t *testing.T) (*TestHelper, *repository.ProjectRepository, plan.Project) {
	t.Helper()
	h := NewTestHelper(t)
	h.InitProject("plan-preparation", "us-west-2").AssertSuccess(t)
	h.injectImageIntoPlan(t, "img-prep", "bundle", "mdl-prep")
	repo := repository.NewWithPaths(
		filepath.Join(h.tempDir, defaults.PlanFileName),
		filepath.Join(h.tempDir, defaults.StateFileName),
	)
	desired, err := repo.ReadPlan()
	if err != nil {
		t.Fatal(err)
	}
	return h, repo, desired
}

func TestPlan_PreparationClearsOnlySatisfiedAssetIntent(t *testing.T) {
	for _, test := range []struct {
		name              string
		intent            common.Action
		modelStatus       state.ModelStatus
		imageStatus       state.ImageStatus
		fingerprint       string
		wantModelIntent   common.Action
		wantImageIntent   common.Action
		wantContentChange bool
	}{
		{name: "ready create", intent: common.ActionCreate, modelStatus: state.ModelStatusReady, imageStatus: state.ImageStatusReady, fingerprint: "sha256:e2etest", wantContentChange: true},
		{name: "ready update", intent: common.ActionUpdate, modelStatus: state.ModelStatusReady, imageStatus: state.ImageStatusReady, fingerprint: "sha256:e2etest", wantContentChange: true},
		{name: "pending work", intent: common.ActionCreate, modelStatus: state.ModelStatusStaging, imageStatus: state.ImageStatusBuilding, fingerprint: "sha256:e2etest", wantModelIntent: common.ActionCreate, wantImageIntent: common.ActionCreate},
		{name: "image fingerprint mismatch", intent: common.ActionCreate, modelStatus: state.ModelStatusReady, imageStatus: state.ImageStatusReady, fingerprint: "sha256:older", wantImageIntent: common.ActionCreate, wantContentChange: true},
		{name: "explicit delete", intent: common.ActionDelete, modelStatus: state.ModelStatusReady, imageStatus: state.ImageStatusReady, fingerprint: "sha256:e2etest", wantModelIntent: common.ActionDelete, wantImageIntent: common.ActionDelete},
	} {
		t.Run(test.name, func(t *testing.T) {
			h, repo, desired := planPreparationFixture(t)
			desired.Images[0].OnDeploy = test.intent
			desired.Models = []plan.Model{{
				Component: plan.Component{ID: "mdl-prep", OnDeploy: test.intent},
				Ref:       "org/model",
			}}
			if err := repo.WritePlan(desired); err != nil {
				t.Fatal(err)
			}
			if err := repo.WriteState(state.Project{
				ID:     desired.ID,
				Models: []state.Model{{Component: state.ComponentID("mdl-prep"), Status: test.modelStatus}},
				Images: []state.Image{{
					Component: state.ComponentID("img-prep"), Status: test.imageStatus,
					Build: state.ImageBuild{Destination: state.ImageDestination{Fingerprint: test.fingerprint, AMIID: "ami-ready"}},
				}},
			}); err != nil {
				t.Fatal(err)
			}
			beforePlan := h.ReadPlanFile()
			beforeState, err := os.ReadFile(repo.GetStatePath())
			if err != nil {
				t.Fatal(err)
			}

			h.Run("plan").AssertSuccess(t)
			got, err := repo.ReadPlan()
			if err != nil {
				t.Fatal(err)
			}
			if len(got.Models) != 1 || len(got.Images) != 1 {
				t.Fatalf("plan preparation dropped/duplicated assets: models=%+v images=%+v", got.Models, got.Images)
			}
			if got.Models[0].OnDeploy != test.wantModelIntent || got.Images[0].OnDeploy != test.wantImageIntent {
				t.Fatalf("intent after plan: model=%q image=%q; want model=%q image=%q", got.Models[0].OnDeploy, got.Images[0].OnDeploy, test.wantModelIntent, test.wantImageIntent)
			}
			afterPlan := h.ReadPlanFile()
			if changed := afterPlan != beforePlan; changed != test.wantContentChange {
				t.Fatalf("plan content changed=%v, want %v", changed, test.wantContentChange)
			}
			h.Run("plan").AssertSuccess(t)
			if after := h.ReadPlanFile(); after != afterPlan {
				t.Fatalf("repeated plan preparation changed already-normalized content:\n%s", after)
			}
			assertPlanPreparationStateUnchanged(t, repo, beforeState)
		})
	}
}

func TestPlan_PreparationMaterializesCompletedIntegratedModel(t *testing.T) {
	h, repo, desired := planPreparationFixture(t)
	completed := time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC)
	source := common.ModelSource{
		Type: common.ModelSourceTypeHuggingFace,
		HuggingFace: &common.ModelSourceHuggingFace{
			RepoID: "org/model", Revision: "abc1234567890abcdef1234567890abcdef12345678", PipelineTag: "text-generation",
		},
	}
	desired.Images[0].Resolved.Model = plan.ImageModelSnapshot{Ref: "org/model", Source: source}
	if err := repo.WritePlan(desired); err != nil {
		t.Fatal(err)
	}
	if err := repo.WriteState(state.Project{
		ID: desired.ID,
		Models: []state.Model{{
			Component: state.ComponentID("mdl-prep"), Status: state.ModelStatusReady,
			Source: source, Staging: state.ModelStaging{CompletedAt: &completed},
		}},
		Images: []state.Image{{
			Component: state.ComponentID("img-prep"), Status: state.ImageStatusReady,
			Build: state.ImageBuild{Destination: state.ImageDestination{
				Fingerprint: desired.Images[0].Resolved.Fingerprint, AMIID: "ami-ready",
			}},
		}},
	}); err != nil {
		t.Fatal(err)
	}
	beforeState, err := os.ReadFile(repo.GetStatePath())
	if err != nil {
		t.Fatal(err)
	}
	if len(desired.Models) != 0 {
		t.Fatal("fixture should start without an explicit plan model")
	}

	h.Run("plan").AssertSuccess(t)
	got, err := repo.ReadPlan()
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Models) != 1 || len(got.Images) != 1 {
		t.Fatalf("want one materialized model and its image: %+v", got)
	}
	model := got.Models[0]
	if model.ID != "mdl-prep" || model.Ref != "org/model" || model.OnDeploy != "" || model.Resolved == nil {
		t.Fatalf("materialized model = %+v", model)
	}
	if model.Resolved.Source.BuildContentKey() != source.BuildContentKey() || !model.Resolved.ResolvedAt.Equal(completed) || got.Images[0].OnDeploy != "" {
		t.Fatalf("completion identity/time/intent changed: model=%+v image intent=%q", model.Resolved, got.Images[0].OnDeploy)
	}
	preparedPlan := h.ReadPlanFile()
	h.Run("plan").AssertSuccess(t)
	if after := h.ReadPlanFile(); after != preparedPlan {
		t.Fatalf("repeated plan materialized another model or changed completion data:\n%s", after)
	}
	assertPlanPreparationStateUnchanged(t, repo, beforeState)
}

func assertPlanPreparationStateUnchanged(t *testing.T, repo *repository.ProjectRepository, before []byte) {
	t.Helper()
	after, err := os.ReadFile(repo.GetStatePath())
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(after, before) {
		t.Fatalf("plan preparation changed the state file:\n%s", after)
	}
}
