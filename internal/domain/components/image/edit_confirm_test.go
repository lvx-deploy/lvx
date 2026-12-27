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

	"lvx-deploy/internal/command"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/plan"
)

func TestEditConfirmPrompts_SkipsMetadataOnlyEdit(t *testing.T) {
	name := "renamed"
	img := plan.Image{Resolved: &plan.ImageResolution{}}
	opts := &ImageEditOptions{
		BaseEditOptions: command.BaseEditOptions{Name: &name},
	}
	prompts := (&Handler{}).EditConfirmPrompts(&types.Project{}, img, opts)
	if len(prompts) != 0 {
		t.Fatalf("prompts = %v", prompts)
	}
}

func TestEditConfirmPrompts_RuntimeChangePipelineMismatch(t *testing.T) {
	img := imageWithPipeline("Wan-AI/Wan2.1-T2V-1.3B-Diffusers", "text-to-video", plan.RuntimeTypeVLLM)
	opts := &ImageEditOptions{RuntimeSet: true, Runtime: "vllm"}

	prompts := (&Handler{}).EditConfirmPrompts(&types.Project{}, img, opts)
	if len(prompts) != 0 {
		t.Fatalf("pipeline policy must reject instead of prompting: %v", prompts)
	}
}

func TestEditConfirmPrompts_InstanceChangeHardCapacity(t *testing.T) {
	project := &types.Project{}
	img := plan.Image{
		InstanceType: "g5.xlarge",
		Resolved: &plan.ImageResolution{
			GPU: &plan.ImageGPU{Model: "A10G", Count: 1, MemoryMiB: 22 * 1024, VCPU: 4},
			Model: plan.ImageModelSnapshot{
				Source: common.ModelSource{
					Type: common.ModelSourceTypeHuggingFace,
					HuggingFace: &common.ModelSourceHuggingFace{
						UsedStorageBytes:          storageBytes(51.8),
						EstimatedWeightBytes:      storageBytes(51.7),
						SafetensorsParameterTotal: 1,
					},
				},
			},
		},
	}
	opts := &ImageEditOptions{InstanceTypeSet: true, InstanceType: "g5.xlarge"}

	prompts := (&Handler{}).EditConfirmPrompts(project, img, opts)
	if len(prompts) != 1 {
		t.Fatalf("prompts = %d", len(prompts))
	}
	if prompts[0].Question != editImageInPlanConfirmQuestion {
		t.Fatalf("question = %q", prompts[0].Question)
	}
	if !strings.Contains(prompts[0].WarningSections[0], "Estimated model weight size") {
		t.Fatalf("sections = %v", prompts[0].WarningSections)
	}
}
