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

package assets

import (
	"testing"

	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/plan"
)

func TestFindModelByHFResolution(t *testing.T) {
	models := []plan.Model{{
		Component: plan.ComponentID("mdl-abc12345"),
		Resolved: &plan.ModelResolution{
			Source: common.ModelSource{
				Type: common.ModelSourceTypeHuggingFace,
				HuggingFace: &common.ModelSourceHuggingFace{
					RepoID:   "org/model",
					Revision: "abc123",
				},
			},
		},
	}}
	want := plan.ModelResolution{
		Source: common.ModelSource{
			Type: common.ModelSourceTypeHuggingFace,
			HuggingFace: &common.ModelSourceHuggingFace{
				RepoID:   "org/model",
				Revision: "abc123",
			},
		},
	}
	got := FindModelByHFResolution(models, want)
	if got == nil || got.ID != "mdl-abc12345" {
		t.Fatalf("FindModelByHFResolution() = %#v", got)
	}
}

func TestFindImageByFingerprint(t *testing.T) {
	images := []plan.Image{{
		Component: plan.ComponentID("img-test1234"),
		Resolved: &plan.ImageResolution{
			Fingerprint: "sha256:deadbeef",
		},
	}}
	got := FindImageByFingerprint(images, "sha256:deadbeef")
	if got == nil || got.ID != "img-test1234" {
		t.Fatalf("FindImageByFingerprint() = %#v", got)
	}
}
