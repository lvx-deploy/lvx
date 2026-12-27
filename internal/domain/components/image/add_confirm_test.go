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
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

func TestAddConfirmPrompts_LargeModelNeedsConfirm(t *testing.T) {
	project := &types.Project{}
	img := plan.Image{
		Resolved: &plan.ImageResolution{
			Model: plan.ImageModelSnapshot{
				Ref: "Qwen/Qwen3-8B",
				Source: common.ModelSource{
					Type: common.ModelSourceTypeHuggingFace,
					HuggingFace: &common.ModelSourceHuggingFace{
						RepoID:           "Qwen/Qwen3-8B",
						Revision:         "abc1234567890abcdef1234567890abcdef12345678",
						UsedStorageBytes: 60 * gibibyte,
					},
				},
			},
		},
	}

	prompts := (&Handler{}).AddConfirmPrompts(project, img, nil)
	if len(prompts) != 1 {
		t.Fatalf("prompts = %d, want 1", len(prompts))
	}
	d := prompts[0]
	if len(d.WarningSections) != 1 {
		t.Fatalf("sections = %v", d.WarningSections)
	}
	section := d.WarningSections[0]
	if !strings.Contains(section, "68.4 GB") && !strings.Contains(section, "60.0 GB") {
		t.Fatalf("section = %q", section)
	}
	if !strings.Contains(section, "Large models can significantly increase") {
		t.Fatalf("section = %q", section)
	}
	if strings.Contains(section, "lvx image add") {
		t.Fatalf("section should not suggest re-running image add: %q", section)
	}
	if d.Question != addImageToPlanConfirmQuestion {
		t.Fatalf("question = %q", d.Question)
	}
}

func TestAddConfirmPrompts_VeryLargeModelNeedsStrongConfirm(t *testing.T) {
	project := &types.Project{}
	img := plan.Image{
		Resolved: &plan.ImageResolution{
			Model: plan.ImageModelSnapshot{
				Ref: "Qwen/Qwen3-235B",
				Source: common.ModelSource{
					Type: common.ModelSourceTypeHuggingFace,
					HuggingFace: &common.ModelSourceHuggingFace{
						RepoID:           "Qwen/Qwen3-235B",
						Revision:         "abc1234567890abcdef1234567890abcdef12345678",
						UsedStorageBytes: 212 * gibibyte,
					},
				},
			},
		},
	}

	prompts := (&Handler{}).AddConfirmPrompts(project, img, nil)
	if len(prompts) != 1 {
		t.Fatalf("prompts = %d, want 1", len(prompts))
	}
	if !strings.Contains(prompts[0].WarningSections[0], "very large model") {
		t.Fatalf("section = %q", prompts[0].WarningSections[0])
	}
	if prompts[0].Question != addImageToPlanConfirmQuestion {
		t.Fatalf("question = %q", prompts[0].Question)
	}
}

func TestAddConfirmPrompts_HardCapacityOnly(t *testing.T) {
	project := &types.Project{
		Assets: types.ProjectAssets{
			Models: []plan.Model{{
				Component: plan.ComponentID("mdl-ready001"),
				Resolved: &plan.ModelResolution{
					Source: common.ModelSource{
						Type: common.ModelSourceTypeHuggingFace,
						HuggingFace: &common.ModelSourceHuggingFace{
							Revision: "abc1234567890abcdef1234567890abcdef12345678",
						},
					},
				},
			}},
			StateModels: []state.Model{{
				Component: state.ComponentID("mdl-ready001"),
				Status:    state.ModelStatusReady,
				Source: common.ModelSource{
					Type: common.ModelSourceTypeHuggingFace,
					HuggingFace: &common.ModelSourceHuggingFace{
						Revision: "abc1234567890abcdef1234567890abcdef12345678",
					},
				},
			}},
		},
	}
	img := plan.Image{
		InstanceType: "g5.xlarge",
		Resolved: &plan.ImageResolution{
			GPU: &plan.ImageGPU{Model: "A10G", Count: 1, MemoryMiB: 22 * 1024, VCPU: 4},
			Model: plan.ImageModelSnapshot{
				Ref: "org/big",
				Source: common.ModelSource{
					Type: common.ModelSourceTypeHuggingFace,
					HuggingFace: &common.ModelSourceHuggingFace{
						RepoID:                    "org/big",
						Revision:                  "abc1234567890abcdef1234567890abcdef12345678",
						UsedStorageBytes:          storageBytes(51.8),
						EstimatedWeightBytes:      storageBytes(51.7),
						SafetensorsParameterTotal: 1,
					},
				},
			},
		},
	}

	prompts := (&Handler{}).AddConfirmPrompts(project, img, nil)
	if len(prompts) != 1 {
		t.Fatalf("prompts = %d, want 1", len(prompts))
	}
	sections := prompts[0].WarningSections
	if len(sections) != 1 {
		t.Fatalf("sections = %v", sections)
	}
	if !strings.Contains(sections[0], "Estimated model weight size") {
		t.Fatalf("section = %q", sections[0])
	}
}

func TestAddConfirmPrompts_CombinedDownloadAndCapacity(t *testing.T) {
	project := &types.Project{}
	img := plan.Image{
		InstanceType: "g5.xlarge",
		Resolved: &plan.ImageResolution{
			GPU: &plan.ImageGPU{Model: "A10G", Count: 1, MemoryMiB: 22 * 1024, VCPU: 4},
			Model: plan.ImageModelSnapshot{
				Ref: "Qwen/Qwen3-8B",
				Source: common.ModelSource{
					Type: common.ModelSourceTypeHuggingFace,
					HuggingFace: &common.ModelSourceHuggingFace{
						RepoID:                    "Qwen/Qwen3-8B",
						Revision:                  "abc1234567890abcdef1234567890abcdef12345678",
						UsedStorageBytes:          60 * gibibyte,
						EstimatedWeightBytes:      storageBytes(51.7),
						SafetensorsParameterTotal: 1,
					},
				},
			},
		},
	}

	prompts := (&Handler{}).AddConfirmPrompts(project, img, nil)
	if len(prompts) != 1 {
		t.Fatalf("prompts = %d, want 1", len(prompts))
	}
	merged, ok := clioutput.MergeConfirmDialogs(prompts, "")
	if !ok || len(merged.WarningSections) != 2 {
		t.Fatalf("merged sections = %v, ok=%v", merged.WarningSections, ok)
	}
}

func TestAddConfirmPrompts_SkipsWhenModelAlreadyCached(t *testing.T) {
	project := &types.Project{
		Assets: types.ProjectAssets{
			Models: []plan.Model{{
				Component: plan.ComponentID("mdl-ready001"),
				Resolved: &plan.ModelResolution{
					Source: common.ModelSource{
						Type: common.ModelSourceTypeHuggingFace,
						HuggingFace: &common.ModelSourceHuggingFace{
							Revision: "abc1234567890abcdef1234567890abcdef12345678",
						},
					},
				},
			}},
			StateModels: []state.Model{{
				Component: state.ComponentID("mdl-ready001"),
				Status:    state.ModelStatusReady,
				Source: common.ModelSource{
					Type: common.ModelSourceTypeHuggingFace,
					HuggingFace: &common.ModelSourceHuggingFace{
						Revision: "abc1234567890abcdef1234567890abcdef12345678",
					},
				},
			}},
		},
	}
	img := plan.Image{
		Resolved: &plan.ImageResolution{
			Model: plan.ImageModelSnapshot{
				Ref: "Qwen/Qwen3-8B",
				Source: common.ModelSource{
					Type: common.ModelSourceTypeHuggingFace,
					HuggingFace: &common.ModelSourceHuggingFace{
						RepoID:           "Qwen/Qwen3-8B",
						Revision:         "abc1234567890abcdef1234567890abcdef12345678",
						UsedStorageBytes: 212 * gibibyte,
					},
				},
			},
		},
	}

	prompts := (&Handler{}).AddConfirmPrompts(project, img, nil)
	if len(prompts) != 0 {
		t.Fatalf("prompts = %v, want none for cached model without hard capacity", prompts)
	}
}

func TestAddConfirmPrompts_SkipsBelowThreshold(t *testing.T) {
	project := &types.Project{}
	img := plan.Image{
		Resolved: &plan.ImageResolution{
			Model: plan.ImageModelSnapshot{
				Ref: "BAAI/bge-small-en-v1.5",
				Source: common.ModelSource{
					Type: common.ModelSourceTypeHuggingFace,
					HuggingFace: &common.ModelSourceHuggingFace{
						RepoID:           "BAAI/bge-small-en-v1.5",
						Revision:         "abc1234567890abcdef1234567890abcdef12345678",
						UsedStorageBytes: 1 * gibibyte,
					},
				},
			},
		},
	}

	prompts := (&Handler{}).AddConfirmPrompts(project, img, nil)
	if len(prompts) != 0 {
		t.Fatalf("prompts = %v, want none below threshold", prompts)
	}
}

func TestAddConfirmPrompts_PipelineMismatchIsNotConfirmable(t *testing.T) {
	img := imageWithPipeline("Wan-AI/Wan2.1-T2V-1.3B-Diffusers", "text-to-video", plan.RuntimeTypeVLLM)
	prompts := (&Handler{}).AddConfirmPrompts(&types.Project{}, img, nil)
	if len(prompts) != 0 {
		t.Fatalf("pipeline policy must reject instead of prompting: %v", prompts)
	}
}

func TestAddConfirmPrompts_PipelineMatchSilent(t *testing.T) {
	img := imageWithPipeline("Qwen/Qwen2.5-0.5B-Instruct", "text-generation", plan.RuntimeTypeVLLM)
	prompts := (&Handler{}).AddConfirmPrompts(&types.Project{}, img, nil)
	if len(prompts) != 0 {
		t.Fatalf("prompts = %v, want none for a matching pair", prompts)
	}
}

func TestAddConfirmPrompts_OtherKnownPipelineIsOutOfScope(t *testing.T) {
	img := imageWithPipeline("org/ner", "token-classification", plan.RuntimeTypeVLLM)
	prompts := (&Handler{}).AddConfirmPrompts(&types.Project{}, img, nil)
	if len(prompts) != 0 {
		t.Fatalf("pipeline policy must reject instead of prompting: %v", prompts)
	}
}

func TestAddConfirmPrompts_EmbeddingPipeline(t *testing.T) {
	img := imageWithPipeline("BAAI/bge-small-en-v1.5", "feature-extraction", plan.RuntimeTypeVLLM)
	prompts := (&Handler{}).AddConfirmPrompts(&types.Project{}, img, nil)
	if len(prompts) != 0 {
		t.Fatalf("pipeline policy must reject instead of prompting: %v", prompts)
	}
}

func TestBuildFailureHint_NonTextPipelineIsOutOfScope(t *testing.T) {
	img := imageWithPipeline("Wan-AI/Wan2.1-T2V-1.3B-Diffusers", "text-to-video", plan.RuntimeTypeVLLM)
	hint := BuildFailureHint(img)
	if !hint.Resolved || !strings.Contains(hint.Note, "inference images require text-generation") || strings.Contains(hint.Note, "vllm-omni") {
		t.Fatalf("hint = %#v", hint)
	}
}

func TestBuildFailureHint_SuitedOmitsNote(t *testing.T) {
	img := imageWithPipeline("Qwen/Qwen2.5-0.5B-Instruct", "text-generation", plan.RuntimeTypeVLLM)
	hint := BuildFailureHint(img)
	if !hint.Resolved || hint.Note != "" {
		t.Fatalf("hint = %#v", hint)
	}
}

func TestBuildFailureHint_DerivedTextOnlyOmitsIncompatiblePipelineNote(t *testing.T) {
	img := imageWithPipeline("Qwen/Qwen3.5-4B", "image-text-to-text", plan.RuntimeTypeVLLM)
	img.Resolved.Runtime.Tag = "v0.34.0"
	img.Resolved.TextOnly = true
	img.Resolved.ReasoningParser = "qwen3"
	img.Resolved.Model.Source.HuggingFace.Config = &common.HFModelConfig{Architectures: []string{"Qwen3_5ForConditionalGeneration"}, ModelType: "qwen3_5", TextModelType: "qwen3_5_text"}
	hint := BuildFailureHint(img)
	if !hint.Resolved || hint.Note != "" {
		t.Fatalf("hint = %#v", hint)
	}
}

func TestBuildFailureHint_MissingResolution(t *testing.T) {
	hint := BuildFailureHint(plan.Image{})
	if hint.Resolved || hint.Note != "" {
		t.Fatalf("hint = %#v", hint)
	}
}

func TestAddConfirmPrompts_NonTextPipelineDoesNotJoinDownloadConfirm(t *testing.T) {
	img := imageWithPipeline("org/video", "text-to-video", plan.RuntimeTypeVLLM)
	img.Resolved.Model.Source.HuggingFace.UsedStorageBytes = 60 * gibibyte
	img.Resolved.Model.Source.HuggingFace.Revision = "abc1234567890abcdef1234567890abcdef12345678"

	prompts := (&Handler{}).AddConfirmPrompts(&types.Project{}, img, nil)
	merged, ok := clioutput.MergeConfirmDialogs(prompts, "")
	if !ok || len(merged.WarningSections) != 1 {
		t.Fatalf("merged sections = %v, ok=%v", merged.WarningSections, ok)
	}
	if !strings.Contains(merged.WarningSections[0], "Large models can significantly increase") {
		t.Fatalf("first section = %q", merged.WarningSections[0])
	}
	if strings.Contains(merged.WarningSections[0], "text-to-video") {
		t.Fatalf("pipeline rejection must not be a confirm section: %q", merged.WarningSections[0])
	}
	if merged.Question != addImageToPlanConfirmQuestion {
		t.Fatalf("question = %q", merged.Question)
	}
}

func imageWithPipeline(ref, tag string, runtime plan.RuntimeType) plan.Image {
	return plan.Image{
		Resolved: &plan.ImageResolution{
			Model: plan.ImageModelSnapshot{
				Ref: ref,
				Source: common.ModelSource{
					Type: common.ModelSourceTypeHuggingFace,
					HuggingFace: &common.ModelSourceHuggingFace{
						RepoID:      ref,
						PipelineTag: tag,
					},
				},
			},
			Runtime: plan.ImageRuntimeSnapshot{Type: runtime},
		},
	}
}

func TestFormatStorageSize(t *testing.T) {
	if got := formatStorageSize(60 * gibibyte); got != "60.0 GB" {
		t.Fatalf("formatStorageSize = %q", got)
	}
}

func TestAddConfirmPrompts_InstanceJumpIsStrict(t *testing.T) {
	img := plan.Image{Resolved: &plan.ImageResolution{}}
	opts := &ImageAddOptions{
		instanceJumpSection: "g5.xlarge is not offered in us-west-1.\nThe closest GPU offered there is p5.48xlarge (8× H100, 640 GiB).",
		instanceJumpSkip:    "Pass --instance-type p5.48xlarge to use it.",
	}
	prompts := (&Handler{}).AddConfirmPrompts(&types.Project{}, img, opts)
	merged, ok := clioutput.MergeConfirmDialogs(prompts, "")
	if !ok || !merged.Strict {
		t.Fatalf("merged = %#v ok=%v", merged, ok)
	}
	if !strings.Contains(merged.WarningSections[0], "p5.48xlarge") || !strings.Contains(merged.StrictSkip, "--instance-type p5.48xlarge") {
		t.Fatalf("merged = %#v", merged)
	}
	if merged.Question != addImageToPlanConfirmQuestion {
		t.Fatalf("question = %q", merged.Question)
	}
}
