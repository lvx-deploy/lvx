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

package image

import (
	"strings"
	"testing"

	"lvx-deploy/internal/clioutput"
	"lvx-deploy/internal/inferencepolicy"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

func TestAddBuildPipelineHint_PendingPlanModel(t *testing.T) {
	project := &types.Project{
		Assets: types.ProjectAssets{
			Models: []plan.Model{{
				Component: plan.ComponentIDName("mdl-abc12345", "small-model"),
			}},
		},
	}
	img := plan.Image{
		Component: plan.ComponentID("img-test1234"),
		ModelID:   "mdl-abc12345",
		Resolved: &plan.ImageResolution{
			Runtime: plan.ImageRuntimeSnapshot{Digest: "sha256:runtime"},
		},
	}

	msg, ok := addBuildPipelineHint(project, img)
	if !ok {
		t.Fatal("expected pipeline hint")
	}
	if !strings.Contains(msg.Details, "lvx plan") {
		t.Fatalf("details = %q", msg.Details)
	}
}

func TestRuntimeVersionPolicyNotices(t *testing.T) {
	imageWithTag := func(tag string) plan.Image {
		return plan.Image{
			Component: plan.ComponentIDName("img-test1234", "test"),
			Resolved: &plan.ImageResolution{
				Runtime: plan.ImageRuntimeSnapshot{Type: plan.RuntimeTypeVLLM, Tag: tag},
			},
		}
	}

	if got := runtimeVersionPolicyNotices(imageWithTag("v0.36.0"), "", inferencepolicy.ActionCreate); len(got) != 0 {
		t.Fatalf("qualified default notices = %+v", got)
	}

	if got := runtimeVersionPolicyNotices(imageWithTag("v0.36.0"), "vllm@latest", inferencepolicy.ActionCreate); len(got) != 0 {
		t.Fatalf("latest matching default notices = %+v", got)
	}

	got := runtimeVersionPolicyNotices(imageWithTag("v0.31.0"), "vllm@v0.31.0", inferencepolicy.ActionCreate)
	if len(got) != 1 || got[0].Code != clioutput.WarnInferenceRuntimeVersionUnverified || got[0].Level != clioutput.LevelInfo {
		t.Fatalf("non-default notices = %+v", got)
	}
	for _, want := range []string{"Image test (img-test1234)", "v0.31.0", "recommended default is v0.36.0"} {
		if !strings.Contains(got[0].Details, want) {
			t.Fatalf("details missing %q: %s", want, got[0].Details)
		}
	}
}

func TestAddBuildPipelineHint_IntegratedHFReadyDepsSkipped(t *testing.T) {
	project := &types.Project{}
	img := plan.Image{
		ModelID: "mdl-ephemeral1",
		Resolved: &plan.ImageResolution{
			Model: plan.ImageModelSnapshot{
				Source: common.ModelSource{
					Type: common.ModelSourceTypeHuggingFace,
					HuggingFace: &common.ModelSourceHuggingFace{
						RepoID:   "org/model",
						Revision: "abc1234567890abcdef1234567890abcdef12345678",
					},
				},
			},
			Runtime: plan.ImageRuntimeSnapshot{Digest: "sha256:runtime"},
		},
	}

	_, ok := addBuildPipelineHint(project, img)
	if ok {
		t.Fatal("expected no hint when integrated HF model and runtime are build-ready")
	}
}

func TestAddBuildPipelineHint_ReadyDepsSkipped(t *testing.T) {
	project := &types.Project{
		Assets: types.ProjectAssets{
			Models: []plan.Model{{Component: plan.ComponentID("mdl-abc12345")}},
			StateModels: []state.Model{{
				Component: state.ComponentID("mdl-abc12345"),
				Status:    state.ModelStatusReady,
			}},
		},
	}
	img := plan.Image{
		ModelID: "mdl-abc12345",
		Resolved: &plan.ImageResolution{
			Runtime: plan.ImageRuntimeSnapshot{Digest: "sha256:runtime"},
		},
	}

	_, ok := addBuildPipelineHint(project, img)
	if ok {
		t.Fatal("expected no hint when deps are READY")
	}
}

func TestAddBuildPipelineHint_MissingRuntimeDigest(t *testing.T) {
	project := &types.Project{
		Assets: types.ProjectAssets{
			Models: []plan.Model{{Component: plan.ComponentIDName("mdl-abc12345", "small-model")}},
			StateModels: []state.Model{{
				Component: state.ComponentID("mdl-abc12345"),
				Status:    state.ModelStatusReady,
			}},
		},
	}
	img := plan.Image{
		ModelID:  "mdl-abc12345",
		Resolved: &plan.ImageResolution{},
	}

	msg, ok := addBuildPipelineHint(project, img)
	if !ok {
		t.Fatal("expected pipeline hint when runtime digest missing")
	}
	if !strings.Contains(msg.Details, "lvx plan") {
		t.Fatalf("details = %q", msg.Details)
	}
}
