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
	"testing"

	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/plan"
)

func TestCanDelete_AllowsWhenImageReferencesModel(t *testing.T) {
	d := &deleter{}
	mdl := &plan.Model{Component: plan.ComponentIDName("mdl-abc12345", "tiny")}
	project := types.Project{
		Assets: types.ProjectAssets{
			Images: []plan.Image{{
				Component: plan.ComponentID("img-test1234"),
				ModelID:   "mdl-abc12345",
			}},
		},
	}

	ok, reason, blockedBy := d.CanDelete(mdl, project)
	if !ok {
		t.Fatalf("CanDelete = false, reason=%q blockedBy=%v", reason, blockedBy)
	}
	if reason != "" || blockedBy != 0 {
		t.Fatalf("reason=%q blockedBy=%v, want empty", reason, blockedBy)
	}
}
