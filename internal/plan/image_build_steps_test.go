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

package plan

import (
	"strings"
	"testing"

	"lvx-deploy/internal/planner"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

func TestImageBuildSubsteps_HuggingFaceIntegrated(t *testing.T) {
	img := plan.Image{
		Component: plan.ComponentIDName("img-1", "tinyllimg"),
		ModelID:   "mdl-1",
		Resolved: &plan.ImageResolution{
			Model: plan.ImageModelSnapshot{
				Ref: "TinyLlama/TinyLlama-1.1B-Chat-v1.0",
				Source: common.ModelSource{
					Type: common.ModelSourceTypeHuggingFace,
					HuggingFace: &common.ModelSourceHuggingFace{
						RepoID:   "TinyLlama/TinyLlama-1.1B-Chat-v1.0",
						Revision: "fe8a4ea1",
					},
				},
			},
			Runtime: plan.ImageRuntimeSnapshot{Type: plan.RuntimeType("vllm"), Tag: "v0.28.0"},
		},
	}

	steps := imageBuildSubsteps(img, nil)
	joined := joinSubstepDisplays(steps)
	for _, want := range []string{
		"Launch ephemeral build worker",
		"Downloading model from Hugging Face (TinyLlama/TinyLlama-1.1B-Chat-v1.0) (parallel with runtime pull)",
		"Pull vllm@v0.28.0 runtime via ECR pull-through cache (parallel with model acquisition)",
		"Stage model artifacts to project storage (parallel with container warm and verify)",
		"Warm inference container and verify health",
		"Install lvx-auth sidecar and create launch image snapshot",
	} {
		if !strings.Contains(joined, want) {
			t.Fatalf("missing %q in substeps:\n%s", want, joined)
		}
	}
}

func TestImageBuildSubsteps_ModelReadyInS3(t *testing.T) {
	img := plan.Image{
		ModelID: "mdl-1",
		Resolved: &plan.ImageResolution{
			Model:   plan.ImageModelSnapshot{Source: common.ModelSource{Type: common.ModelSourceTypeHuggingFace}},
			Runtime: plan.ImageRuntimeSnapshot{Type: plan.RuntimeType("vllm"), Tag: "v0.28.0"},
		},
	}
	stateModels := []state.Model{{
		Component: state.ComponentID("mdl-1"),
		Status:    state.ModelStatusReady,
	}}

	steps := imageBuildSubsteps(img, stateModels)
	joined := joinSubstepDisplays(steps)
	if strings.Contains(joined, "Hugging Face") {
		t.Fatalf("ready model should not show HF download: %s", joined)
	}
	if !strings.Contains(joined, "Sync model artifacts from project storage (parallel with runtime pull)") {
		t.Fatalf("expected parallel S3 sync substeps: %s", joined)
	}
	if !strings.Contains(joined, "parallel with model acquisition") {
		t.Fatalf("expected parallel runtime pull substep: %s", joined)
	}
	if strings.Contains(joined, "parallel with bake") || strings.Contains(joined, "parallel with image build") {
		t.Fatalf("ready model should not show background staging: %s", joined)
	}
}

func TestImagePendingDeps_IntegratedHFModel(t *testing.T) {
	img := plan.Image{
		ModelID: "mdl-1",
		Resolved: &plan.ImageResolution{
			Model: plan.ImageModelSnapshot{
				Source: common.ModelSource{
					Type: common.ModelSourceTypeHuggingFace,
					HuggingFace: &common.ModelSourceHuggingFace{
						RepoID:   "org/model",
						Revision: "abc123",
					},
				},
			},
			Runtime: plan.ImageRuntimeSnapshot{Digest: "sha256:runtime"},
		},
	}
	pending := imagePendingDeps(
		img,
		planModelMap([]plan.Model{{Component: plan.ComponentID("mdl-1")}}),
		nil,
	)
	if len(pending) != 0 {
		t.Fatalf("pending = %#v, want none for integrated HF build", pending)
	}
}

func TestPlanStepsForOperation_ImageBuildNoPendingModel(t *testing.T) {
	img := plan.Image{
		Component: plan.ComponentIDName("img-1", "tinyllimg"),
		ModelID:   "mdl-1",
		Resolved: &plan.ImageResolution{
			Model: plan.ImageModelSnapshot{
				Ref: "org/model",
				Source: common.ModelSource{
					Type: common.ModelSourceTypeHuggingFace,
					HuggingFace: &common.ModelSourceHuggingFace{
						RepoID:   "org/model",
						Revision: "abc123",
					},
				},
			},
			Runtime: plan.ImageRuntimeSnapshot{Type: plan.RuntimeType("vllm"), Tag: "v0.28.0", Digest: "sha256:rt"},
		},
	}
	diff := &planner.DiffResult{
		Plan: &types.Project{
			Assets: types.ProjectAssets{
				Models: []plan.Model{{Component: plan.ComponentID("mdl-1")}},
			},
		},
		State: &types.Project{},
	}
	op := planner.Operation{
		Action:        common.ActionStaging,
		ComponentType: common.ComponentKindImage,
		Component:     img,
	}
	opts := PlanStepsOptions{Diff: diff, Verbose: true}
	steps := PlanStepsForOperation(op, opts)
	for _, step := range steps {
		if strings.Contains(step.Display, "waiting for model") {
			t.Fatalf("model wait must not be a substep: %q", step.Display)
		}
	}
	if len(steps) < 5 {
		t.Fatalf("expected detailed build substeps, got %d: %+v", len(steps), steps)
	}
}
