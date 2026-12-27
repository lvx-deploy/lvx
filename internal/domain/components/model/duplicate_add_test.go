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

package model

import (
	"strings"
	"testing"

	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/plan"
)

func TestDuplicateAddPrompt_Found(t *testing.T) {
	project := &types.Project{
		Assets: types.ProjectAssets{
			Models: []plan.Model{{
				Component: plan.ComponentIDName("mdl-existing1", "existing"),
				Resolved: &plan.ModelResolution{
					Source: common.ModelSource{
						Type: common.ModelSourceTypeHuggingFace,
						HuggingFace: &common.ModelSourceHuggingFace{
							RepoID:   "org/model",
							Revision: "abc123",
						},
					},
				},
			}},
		},
	}
	candidate := plan.Model{
		Resolved: &plan.ModelResolution{
			Source: common.ModelSource{
				Type: common.ModelSourceTypeHuggingFace,
				HuggingFace: &common.ModelSourceHuggingFace{
					RepoID:   "org/model",
					Revision: "abc123",
				},
			},
		},
	}

	prompt, ok := (&Handler{}).DuplicateAddPrompt(project, candidate)
	if !ok {
		t.Fatal("expected duplicate prompt")
	}
	if !strings.Contains(prompt, "existing (mdl-existing1)") || !strings.Contains(prompt, "org/model@abc123") {
		t.Fatalf("prompt = %q", prompt)
	}
}

func TestDuplicateAddPrompt_NotFound(t *testing.T) {
	project := &types.Project{}
	candidate := plan.Model{
		Resolved: &plan.ModelResolution{
			Source: common.ModelSource{
				Type: common.ModelSourceTypeHuggingFace,
				HuggingFace: &common.ModelSourceHuggingFace{
					RepoID:   "org/model",
					Revision: "abc123",
				},
			},
		},
	}
	_, ok := (&Handler{}).DuplicateAddPrompt(project, candidate)
	if ok {
		t.Fatal("expected no duplicate prompt")
	}
}
