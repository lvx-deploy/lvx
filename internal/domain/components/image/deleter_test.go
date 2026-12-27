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
	"testing"

	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/plan"
)

func TestCanDelete_BlocksWhenServiceReferencesImage(t *testing.T) {
	d := &deleter{}
	img := &plan.Image{Component: plan.ComponentIDName("img-test1234", "bundle")}
	project := types.Project{
		Services: []types.Service{{
			ID: "srv-abc12345",
			Plan: types.ServiceConfig{
				Name:    "api",
				ImageID: "img-test1234",
			},
		}},
	}

	ok, reason, blockedBy := d.CanDelete(img, project)
	if ok {
		t.Fatal("expected CanDelete = false when a service references the image")
	}
	if reason != "has dependent components" {
		t.Fatalf("reason = %q", reason)
	}
	if blockedBy != 1 {
		t.Fatalf("blockedBy len = %d, want 1", blockedBy)
	}
}

func TestCanDelete_AllowsWhenServiceMarkedDelete(t *testing.T) {
	d := &deleter{}
	img := &plan.Image{Component: plan.ComponentIDName("img-test1234", "bundle")}
	project := types.Project{
		Services: []types.Service{{
			ID:       "srv-abc12345",
			OnDeploy: common.ActionDelete,
			Plan: types.ServiceConfig{
				Name:    "api",
				ImageID: "img-test1234",
			},
		}},
	}

	ok, reason, blockedBy := d.CanDelete(img, project)
	if !ok {
		t.Fatalf("CanDelete = false, reason=%q blockedBy=%v", reason, blockedBy)
	}
}

func TestCanDelete_AllowsWhenNoServiceReferencesImage(t *testing.T) {
	d := &deleter{}
	img := &plan.Image{Component: plan.ComponentIDName("img-test1234", "bundle")}
	project := types.Project{
		Services: []types.Service{{
			ID: "srv-abc12345",
			Plan: types.ServiceConfig{
				Name:    "api",
				ImageID: "img-other000",
			},
		}},
	}

	ok, reason, blockedBy := d.CanDelete(img, project)
	if !ok {
		t.Fatalf("CanDelete = false, reason=%q blockedBy=%v", reason, blockedBy)
	}
	if reason != "" || blockedBy != 0 {
		t.Fatalf("reason=%q blockedBy=%v, want empty", reason, blockedBy)
	}
}
