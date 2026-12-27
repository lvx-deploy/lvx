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

	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/plan"
)

func TestPartitionImageDeletes_UnreferencedBeforeBuild(t *testing.T) {
	services := []types.Service{}
	toDestroy := []plan.Image{
		{Component: plan.Component{ID: "img-old", Name: "old"}},
	}
	before, after := PartitionImageDeletes(services, toDestroy)
	if len(before) != 1 || before[0].ID != "img-old" {
		t.Fatalf("before=%v, want img-old", before)
	}
	if len(after) != 0 {
		t.Fatalf("after=%v, want empty", after)
	}
}

func TestPartitionImageDeletes_ReferencedAfterServices(t *testing.T) {
	services := []types.Service{{
		ID: "srv-1",
		Plan: types.ServiceConfig{
			Name:    "api",
			ImageID: "img-old",
		},
		OnDeploy: common.ActionDelete,
	}}
	toDestroy := []plan.Image{
		{Component: plan.Component{ID: "img-old", Name: "old"}},
	}
	before, after := PartitionImageDeletes(services, toDestroy)
	if len(before) != 0 {
		t.Fatalf("before=%v, want empty while service still references image", before)
	}
	if len(after) != 1 || after[0].ID != "img-old" {
		t.Fatalf("after=%v, want img-old", after)
	}
}

func TestBuildOperations_ImageDeleteBeforeBuildWhenUnreferenced(t *testing.T) {
	oldImg := plan.Image{Component: plan.Component{ID: "img-old", Name: "tinyll6", OnDeploy: common.ActionDelete}}
	newImg := plan.Image{Component: plan.Component{ID: "img-new", Name: "tinyll7", OnDeploy: common.ActionCreate}}
	p := &Planner{
		plan: &types.Project{Assets: types.ProjectAssets{Images: []plan.Image{oldImg, newImg}}},
		diff: &DiffResult{
			Images: ImageDiff{
				ToBuild:   []plan.Image{newImg},
				ToDestroy: []plan.Image{oldImg},
			},
		},
	}
	ops := p.buildOperationOrder()
	var deleteIdx, buildIdx = -1, -1
	for i, op := range ops {
		if op.ComponentID == "img-old" && op.Action == common.ActionDelete {
			deleteIdx = i
		}
		if op.ComponentID == "img-new" && op.Action == common.ActionStaging {
			buildIdx = i
		}
	}
	if deleteIdx < 0 || buildIdx < 0 {
		t.Fatalf("expected delete and build ops, got ops=%v", ops)
	}
	if deleteIdx > buildIdx {
		t.Fatalf("delete index %d after build index %d", deleteIdx, buildIdx)
	}
}

func TestBuildOperations_ImageDeleteAfterServiceWhenReferencedAndBuildPending(t *testing.T) {
	oldImg := plan.Image{Component: plan.Component{ID: "img-old", Name: "old", OnDeploy: common.ActionDelete}}
	newImg := plan.Image{Component: plan.Component{ID: "img-new", Name: "new", OnDeploy: common.ActionCreate}}
	srv := types.Service{
		ID:       "srv-1",
		OnDeploy: common.ActionDelete,
		Plan:     types.ServiceConfig{Name: "api", ImageID: "img-old"},
	}
	p := &Planner{
		plan: &types.Project{
			Services: []types.Service{srv},
			Assets:   types.ProjectAssets{Images: []plan.Image{oldImg, newImg}},
		},
		diff: &DiffResult{
			Services: ServiceDiff{ToDestroy: []types.Service{srv}},
			Images: ImageDiff{
				ToBuild:   []plan.Image{newImg},
				ToDestroy: []plan.Image{oldImg},
			},
		},
	}
	ops := p.buildOperationOrder()
	var serviceDeleteIdx, imageDeleteIdx, buildIdx = -1, -1, -1
	for i, op := range ops {
		switch {
		case op.ComponentID == "srv-1" && op.Action == common.ActionDelete:
			serviceDeleteIdx = i
		case op.ComponentID == "img-old" && op.Action == common.ActionDelete:
			imageDeleteIdx = i
		case op.ComponentID == "img-new" && op.Action == common.ActionStaging:
			buildIdx = i
		}
	}
	if buildIdx < 0 || serviceDeleteIdx < 0 || imageDeleteIdx < 0 {
		t.Fatalf("missing expected ops: build=%d serviceDelete=%d imageDelete=%d ops=%v", buildIdx, serviceDeleteIdx, imageDeleteIdx, ops)
	}
	if buildIdx > serviceDeleteIdx {
		t.Fatalf("build at %d should precede service delete at %d", buildIdx, serviceDeleteIdx)
	}
	if imageDeleteIdx < serviceDeleteIdx {
		t.Fatalf("image delete at %d should follow service delete at %d", imageDeleteIdx, serviceDeleteIdx)
	}
}
