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

package service

import (
	"strings"
	"testing"

	"lvx-deploy/internal/clioutput"
	"lvx-deploy/internal/ec2offer"
	"lvx-deploy/internal/instancepolicy"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/plan"
)

func TestAddPostMessages_OversizeUsesFleetType(t *testing.T) {
	project := &types.Project{
		Assets: types.ProjectAssets{Images: []plan.Image{{
			Component:    plan.ComponentIDName("img-1", "bundle"),
			InstanceType: "g5.xlarge",
			Resolved: &plan.ImageResolution{
				Architecture: "x86_64",
				Runtime:      plan.ImageRuntimeSnapshot{Type: plan.RuntimeTypeVLLM},
				GPU:          &plan.ImageGPU{Count: 1, MemoryMiB: 22888},
				Model: plan.ImageModelSnapshot{
					Source: common.ModelSource{
						Type: common.ModelSourceTypeHuggingFace,
						HuggingFace: &common.ModelSourceHuggingFace{
							UsedStorageBytes: storageGiB(80),
						},
					},
				},
			},
		}}},
	}
	offerings := instancepolicy.Snapshot{
		Checked: true,
		Shapes: []instancepolicy.Offering{
			{Shape: ec2offer.GPUShape{Type: "g5.xlarge", GPUCount: 1, GPUMemoryMiB: 22888}, Architecture: "x86_64"},
			{Shape: ec2offer.GPUShape{Type: "g5.12xlarge", GPUCount: 4, GPUMemoryMiB: 22888}, Architecture: "x86_64"},
		},
	}
	msgs := (&Handler{}).AddPostMessages(t.Context(), project, types.Service{
		Plan: types.ServiceConfig{
			ImageID:      "img-1",
			InstanceType: "g5.12xlarge",
			GPU:          &plan.ImageGPU{Count: 1, MemoryMiB: 22888},
		},
	}, &ServiceAddOptions{instanceOfferings: offerings})
	if len(msgs) != 1 {
		t.Fatalf("msgs=%d", len(msgs))
	}
	if msgs[0].Code != clioutput.WarnServiceInstanceRepositoryOversizeNoExample {
		t.Fatalf("code=%s", msgs[0].Code)
	}
	if !strings.Contains(msgs[0].Details, "g5.12xlarge") {
		t.Fatalf("details=%q", msgs[0].Details)
	}
	if strings.Contains(msgs[0].Details, "image build") {
		t.Fatalf("details=%q", msgs[0].Details)
	}
}
