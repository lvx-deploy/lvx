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

package planner

import (
	"testing"

	"lvx-deploy/internal/staging/readiness"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

func TestImageBuildPipeline_StagingCombos(t *testing.T) {
	const modelID = "mdl-test1234"

	hfSource := common.ModelSource{
		Type: common.ModelSourceTypeHuggingFace,
		HuggingFace: &common.ModelSourceHuggingFace{
			RepoID:   "org/model",
			Revision: "abc123def456",
		},
	}

	cases := []struct {
		name       string
		planModel  plan.Model
		stateModel *state.Model
		image      plan.Image
		wantStage  int
		wantBuild  int
	}{
		{
			name: "unstaged model unstaged runtime integrated HF",
			planModel: plan.Model{
				Component: plan.Component{ID: modelID, OnDeploy: common.ActionCreate},
			},
			image: plan.Image{
				Component: plan.Component{ID: "img-1", OnDeploy: common.ActionCreate},
				ModelID:   modelID,
				Resolved: &plan.ImageResolution{
					Model:   plan.ImageModelSnapshot{Source: hfSource},
					Runtime: plan.ImageRuntimeSnapshot{Type: "vllm", Tag: "v0.31.0"},
				},
			},
			wantStage: 0,
			wantBuild: 1,
		},
		{
			name: "staged model staged runtime",
			planModel: plan.Model{
				Component: plan.Component{ID: modelID, OnDeploy: common.ActionCreate},
			},
			stateModel: &state.Model{
				Component: state.ComponentID(modelID),
				Status:    state.ModelStatusReady,
			},
			image: plan.Image{
				Component: plan.Component{ID: "img-2", OnDeploy: common.ActionCreate},
				ModelID:   modelID,
				Resolved: &plan.ImageResolution{
					Model:   plan.ImageModelSnapshot{Source: hfSource},
					Runtime: plan.ImageRuntimeSnapshot{Type: "vllm", Tag: "v0.31.0", Digest: "sha256:runtime"},
				},
			},
			wantStage: 0,
			wantBuild: 1,
		},
		{
			name: "unstaged model staged runtime explicit stage",
			planModel: plan.Model{
				Component: plan.Component{ID: modelID, OnDeploy: common.ActionCreate},
			},
			image: plan.Image{
				Component: plan.Component{ID: "img-3", OnDeploy: common.ActionCreate},
				ModelID:   modelID,
				Resolved: &plan.ImageResolution{
					Model:   plan.ImageModelSnapshot{Ref: "org/model"},
					Runtime: plan.ImageRuntimeSnapshot{Type: "vllm", Tag: "v0.31.0", Digest: "sha256:runtime"},
				},
			},
			wantStage: 1,
			wantBuild: 1,
		},
		{
			name: "staged model unstaged runtime",
			planModel: plan.Model{
				Component: plan.Component{ID: modelID, OnDeploy: common.ActionCreate},
			},
			stateModel: &state.Model{
				Component: state.ComponentID(modelID),
				Status:    state.ModelStatusReady,
			},
			image: plan.Image{
				Component: plan.Component{ID: "img-4", OnDeploy: common.ActionCreate},
				ModelID:   modelID,
				Resolved: &plan.ImageResolution{
					Model:   plan.ImageModelSnapshot{Source: hfSource},
					Runtime: plan.ImageRuntimeSnapshot{Type: "vllm", Tag: "v0.31.0"},
				},
			},
			wantStage: 0,
			wantBuild: 1,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			planModels := []plan.Model{tc.planModel}
			planImages := []plan.Image{tc.image}
			var stateModels []state.Model
			if tc.stateModel != nil {
				stateModels = []state.Model{*tc.stateModel}
			}

			covered := readiness.ModelCoveredByImageBuild(tc.planModel, planImages, stateModels, nil)
			if tc.name == "unstaged model unstaged runtime integrated HF" && !covered {
				t.Fatal("expected integrated HF model to be covered by image build")
			}
			if tc.wantStage == 1 && covered {
				t.Fatal("expected explicit model staging, not image-build cover")
			}

			modelDiff := compareModels(planModels, stateModels, planImages, &types.Project{})
			if len(modelDiff.ToStage) != tc.wantStage {
				t.Fatalf("ToStage = %d, want %d (worker=%v)", len(modelDiff.ToStage), tc.wantStage, modelDiff.NeedsWorkerCreate)
			}

			imgDiff := compareImages(planImages, nil, &types.Project{})
			if len(imgDiff.ToBuild) != tc.wantBuild {
				t.Fatalf("ToBuild = %d, want %d", len(imgDiff.ToBuild), tc.wantBuild)
			}
		})
	}
}

func TestCompareModels_RestagesMissingManifestBehindReadyImage(t *testing.T) {
	const modelID = "mdl-test1234"
	const imageID = "img-test1234"

	model := plan.Model{Component: plan.Component{ID: modelID}}
	image := plan.Image{
		Component: plan.Component{ID: imageID},
		ModelID:   modelID,
		Resolved: &plan.ImageResolution{Model: plan.ImageModelSnapshot{Source: common.ModelSource{
			Type: common.ModelSourceTypeHuggingFace,
			HuggingFace: &common.ModelSourceHuggingFace{
				RepoID:   "org/model",
				Revision: "abc123def456",
			},
		}}},
	}
	stateModel := state.Model{
		Component: state.Component{ID: modelID},
		Status:    state.ModelStatusError,
	}
	projectState := &types.Project{Assets: types.ProjectAssets{StateImages: []state.Image{{
		Component: state.Component{ID: imageID},
		Status:    state.ImageStatusReady,
	}}}}

	diff := compareModels([]plan.Model{model}, []state.Model{stateModel}, []plan.Image{image}, projectState)
	if len(diff.ToStage) != 1 || diff.ToStage[0].ID != modelID {
		t.Fatalf("ToStage = %+v, want model %s", diff.ToStage, modelID)
	}
}

func TestBuildExecutionPlan_MultipleConcurrentImageBuilds(t *testing.T) {
	images := []plan.Image{
		{Component: plan.Component{ID: "img-a", Name: "a", OnDeploy: common.ActionCreate}},
		{Component: plan.Component{ID: "img-b", Name: "b", OnDeploy: common.ActionCreate}},
		{Component: plan.Component{ID: "img-c", Name: "c", OnDeploy: common.ActionCreate}},
	}
	project := &types.Project{
		ID:      "prj-test1234",
		Network: testPlanNetwork(false),
		Assets:  types.ProjectAssets{Images: images},
	}
	stateProject := &types.Project{
		ID:      "prj-test1234",
		Network: testStateNetwork(state.NetworkStatusFoundationReady),
	}

	execPlan, err := BuildExecutionPlan(project, stateProject, ExecutionPlanOptions{Mode: PlanModeLocal})
	if err != nil {
		t.Fatal(err)
	}

	if len(execPlan.Operations) != 4 || execPlan.Diff.OperationCount() != 4 {
		t.Fatalf("expected shared staging plus three builds: %+v", execPlan)
	}
	first := execPlan.Operations[0]
	if first.ComponentID != LvxAuthBinariesComponentID ||
		first.ComponentType != common.ComponentKindAuthBinaries || first.Action != common.ActionStaging {
		t.Fatalf("expected auth binaries staged first, got %+v", first)
	}
	for i, op := range execPlan.Operations {
		if op.Number != i+1 || op.Total != 4 {
			t.Fatalf("operation %d has incorrect numbering: %+v", i, op)
		}
	}

	var buildOps []Operation
	for _, op := range execPlan.Operations {
		if op.ComponentType == common.ComponentKindImage && op.Action == common.ActionStaging {
			buildOps = append(buildOps, op)
		}
	}
	if len(buildOps) != 3 {
		t.Fatalf("image build ops = %d, want 3: %+v", len(buildOps), buildOps)
	}
	if buildOps[0].ComponentID != "img-a" || buildOps[1].ComponentID != "img-b" || buildOps[2].ComponentID != "img-c" {
		t.Fatalf("unexpected build order: %+v", buildOps)
	}
}

func TestBuildExecutionPlan_LvxAuthStagingConditions(t *testing.T) {
	for _, tc := range []struct {
		name          string
		intent        common.Action
		status        state.ImageStatus
		projectDelete bool
		wantStage     bool
	}{
		{name: "new build", intent: common.ActionCreate, wantStage: true},
		{name: "failed build retry", status: state.ImageStatusError, wantStage: true},
		{name: "ready image", status: state.ImageStatusReady},
		{name: "image delete", intent: common.ActionDelete, status: state.ImageStatusReady},
		{name: "no build intent"},
		{name: "project delete suppresses build", intent: common.ActionCreate, projectDelete: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			project := &types.Project{Assets: types.ProjectAssets{Images: []plan.Image{{
				Component: plan.Component{ID: "img-test", OnDeploy: tc.intent},
			}}}}
			if tc.projectDelete {
				project.OnDeploy = common.ActionDelete
			}
			deployed := &types.Project{}
			if tc.status != "" {
				deployed.Assets.StateImages = []state.Image{{
					Component: state.ComponentID("img-test"), Status: tc.status,
				}}
			}
			execPlan, err := BuildExecutionPlan(project, deployed, ExecutionPlanOptions{Mode: PlanModeLocal})
			if err != nil {
				t.Fatal(err)
			}
			staging := 0
			for _, op := range execPlan.Operations {
				if op.ComponentID == LvxAuthBinariesComponentID {
					staging++
				}
			}
			want := 0
			if tc.wantStage {
				want = 1
			}
			if staging != want {
				t.Fatalf("auth staging operations = %d, want %d", staging, want)
			}
			if got := execPlan.Diff.OperationCount(); got != len(execPlan.Operations) {
				t.Fatalf("diff count %d differs from operation count %d", got, len(execPlan.Operations))
			}
		})
	}
}

func TestBuildOperations_LvxAuthStagingAfterPrerequisites(t *testing.T) {
	diff := &DiffResult{
		Network:        NetworkDiff{ToCreateFoundation: testPlanNetwork(false)},
		ProjectStorage: ProjectStorageDiff{NeedsBucket: true},
		Credentials:    CredentialsDiff{DockerHubSecret: common.ActionCreate, HuggingFaceSecret: common.ActionCreate},
		Models: ModelDiff{
			ToStage:           []plan.Model{{Component: plan.Component{ID: "mdl-stage"}}},
			NeedsWorkerCreate: true,
		},
		Images: ImageDiff{
			ToBuild:   []plan.Image{{Component: plan.Component{ID: "img-build"}}},
			ToDestroy: []plan.Image{{Component: plan.Component{ID: "img-old"}}},
		},
	}
	ops := (&Planner{diff: diff}).BuildOperations()
	want := []string{
		NetworkFoundationComponentID, ProjectStorageComponentID,
		DockerHubCredentialsComponentID, HuggingFaceCredentialsComponentID,
		"mdl-stage", ModelStagingWorkerComponentID, "img-old",
		LvxAuthBinariesComponentID, "img-build",
	}
	if len(ops) != len(want) || diff.OperationCount() != len(want) {
		t.Fatalf("expected %d operations, got %+v", len(want), ops)
	}
	for i, id := range want {
		if ops[i].ComponentID != id || ops[i].Number != i+1 || ops[i].Total != len(want) {
			t.Fatalf("operation %d: got %+v, want %s numbered %d/%d", i, ops[i], id, i+1, len(want))
		}
	}
}
