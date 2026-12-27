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

package command

import (
	"strings"
	"testing"

	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

func TestDependencyNodesPostOrder_ImageStack(t *testing.T) {
	root := buildDependencyTree(types.Project{
		Services: []types.Service{{
			ID:   "srv-test1234",
			Plan: types.ServiceConfig{Name: "api", ImageID: "img-test1234"},
		}},
		Endpoints: []types.Endpoint{{
			ID:   "ept-test1234",
			Plan: types.EndpointConfig{Name: "public", ServiceID: "srv-test1234"},
		}},
		Keys: []types.Key{{
			ID:   "key-test1234",
			Plan: types.KeyConfig{Name: "default", EndpointID: "ept-test1234"},
		}},
	}, common.ComponentKindImage, "img-test1234", "bundle")

	got := dependencyNodesPostOrder(root)
	if len(got) != 4 {
		t.Fatalf("expected 4 nodes, got %d", len(got))
	}
	wantOrder := []common.ComponentKind{
		common.ComponentKindKey,
		common.ComponentKindEndpoint,
		common.ComponentKindService,
		common.ComponentKindImage,
	}
	for i, kind := range wantOrder {
		if got[i].ComponentKind != kind {
			t.Fatalf("node[%d] kind = %q, want %q", i, got[i].ComponentKind, kind)
		}
	}
}

func TestPlanCascadeDeletes_ImageMarksRuntimeStack(t *testing.T) {
	project := types.Project{
		Assets: types.ProjectAssets{
			Images: []plan.Image{{Component: plan.ComponentIDName("img-test1234", "bundle")}},
			StateImages: []state.Image{{
				Component: state.ComponentID("img-test1234"),
				Status:    state.ImageStatusReady,
			}},
		},
		Services: []types.Service{{
			ID:    "srv-test1234",
			Plan:  types.ServiceConfig{Name: "api", ImageID: "img-test1234"},
			State: types.ServiceState{Status: state.ServiceStatusActive},
		}},
		Endpoints: []types.Endpoint{{
			ID:    "ept-test1234",
			Plan:  types.EndpointConfig{Name: "public", ServiceID: "srv-test1234"},
			State: state.Endpoint{Status: state.EndpointStatusActive},
		}},
		Keys: []types.Key{{
			ID:    "key-test1234",
			Plan:  types.KeyConfig{Name: "default", EndpointID: "ept-test1234"},
			State: state.Key{Status: state.KeyStatusActive},
		}},
	}

	root := buildDependencyTree(project, common.ComponentKindImage, project.Assets.Images[0].ID, project.Assets.Images[0].Name)
	planned, err := planCascadeDeletes(&project, root, cascadeTestAdapters())
	if err != nil {
		t.Fatal(err)
	}
	if len(planned) != 4 {
		t.Fatalf("expected 4 planned components, got %d", len(planned))
	}

	if project.Keys[0].OnDeploy != common.ActionDelete {
		t.Fatal("expected key planned DELETE")
	}
	if project.Endpoints[0].OnDeploy != common.ActionDelete {
		t.Fatal("expected endpoint planned DELETE")
	}
	if project.Services[0].OnDeploy != common.ActionDelete {
		t.Fatal("expected service planned DELETE")
	}
	if project.Assets.Images[0].OnDeploy != common.ActionDelete {
		t.Fatal("expected image planned DELETE")
	}
}

func TestPlanCascadeDeletes_EndpointMarksKeys(t *testing.T) {
	project := types.Project{
		Endpoints: []types.Endpoint{{
			ID:    "ept-test1234",
			Plan:  types.EndpointConfig{Name: "public", ServiceID: "srv-test1234"},
			State: state.Endpoint{Status: state.EndpointStatusActive},
		}},
		Keys: []types.Key{{
			ID:    "key-test1234",
			Plan:  types.KeyConfig{Name: "default", EndpointID: "ept-test1234"},
			State: state.Key{Status: state.KeyStatusActive},
		}},
	}

	root := buildDependencyTree(project, common.ComponentKindEndpoint, project.Endpoints[0].ID, project.Endpoints[0].Plan.Name)
	planned, err := planCascadeDeletes(&project, root, cascadeTestAdapters())
	if err != nil {
		t.Fatal(err)
	}
	if len(planned) != 2 {
		t.Fatalf("expected 2 planned components, got %d", len(planned))
	}
	if project.Keys[0].OnDeploy != common.ActionDelete {
		t.Fatal("expected key planned DELETE")
	}
	if project.Endpoints[0].OnDeploy != common.ActionDelete {
		t.Fatal("expected endpoint planned DELETE")
	}
}

func TestPlanCascadeDeletesRejectsMissingAdapter(t *testing.T) {
	project := types.Project{}
	root := &DependencyNode{ComponentKind: common.ComponentKindKey, ComponentID: "key-test1234"}
	_, err := planCascadeDeletes(&project, root, nil)
	if err == nil || !strings.Contains(err.Error(), "no plan adapter") {
		t.Fatalf("expected missing adapter error, got %v", err)
	}
}

func TestMarkComponentForDeletion_RemovesUndeployedImage(t *testing.T) {
	project := types.Project{
		Assets: types.ProjectAssets{
			Images: []plan.Image{{Component: plan.ComponentID("img-test1234")}},
		},
	}
	removed, err := cascadeTestAdapters()[common.ComponentKindImage].Delete(&project, "img-test1234")
	if err != nil {
		t.Fatal(err)
	}
	if !removed {
		t.Fatal("expected undeployed image to be removed from plan")
	}
	if len(project.Assets.Images) != 0 {
		t.Fatalf("images len = %d, want 0", len(project.Assets.Images))
	}
}

func TestFormatCascadePlannedSummary(t *testing.T) {
	summary := formatCascadePlannedSummary([]cascadePlannedComponent{
		{Kind: common.ComponentKindKey, ID: "key-1", Name: "default"},
		{Kind: common.ComponentKindEndpoint, ID: "ept-1", Name: "public"},
		{Kind: common.ComponentKindService, ID: "srv-1", Name: "api"},
		{Kind: common.ComponentKindImage, ID: "img-1", Name: "bundle"},
	}, "img-1")
	if !strings.Contains(summary, "key default (key-1)") {
		t.Fatalf("summary = %q", summary)
	}
	if strings.Contains(summary, "bundle") {
		t.Fatalf("target should be omitted from summary: %q", summary)
	}
}

func TestFormatCascadeConfirmPrompt(t *testing.T) {
	got := formatCascadeConfirmPrompt(common.ComponentKindImage, "bundle", "img-1", 4)
	if !strings.Contains(got, "4 components") {
		t.Fatalf("prompt = %q", got)
	}
	got = formatCascadeConfirmPrompt(common.ComponentKindEndpoint, "public", "ept-1", 1)
	if !strings.Contains(got, "Are you sure") {
		t.Fatalf("single-component prompt = %q", got)
	}
}

func cascadeTestAdapters() map[common.ComponentKind]DeleteAdapter {
	return map[common.ComponentKind]DeleteAdapter{
		common.ComponentKindImage:    TypedPlanAdapter[plan.Image]{Kind: "image", Collection: func(p *types.Project) *[]plan.Image { return &p.Assets.Images }, ID: func(v plan.Image) string { return v.ID }, SetAction: func(v *plan.Image, a common.Action) { v.OnDeploy = a }, Deployed: func(p *types.Project, id string) bool { return imageExistsInState(p.Assets.StateImages, id) }},
		common.ComponentKindService:  TypedPlanAdapter[types.Service]{Kind: "service", Collection: func(p *types.Project) *[]types.Service { return &p.Services }, ID: func(v types.Service) string { return v.ID }, SetAction: func(v *types.Service, a common.Action) { v.OnDeploy = a }, Deployed: func(p *types.Project, id string) bool { return serviceExistsInState(p.Services, id) }},
		common.ComponentKindEndpoint: TypedPlanAdapter[types.Endpoint]{Kind: "endpoint", Collection: func(p *types.Project) *[]types.Endpoint { return &p.Endpoints }, ID: func(v types.Endpoint) string { return v.ID }, SetAction: func(v *types.Endpoint, a common.Action) { v.OnDeploy = a }, Deployed: func(p *types.Project, id string) bool { return endpointExistsInState(p.Endpoints, id) }},
		common.ComponentKindKey:      TypedPlanAdapter[types.Key]{Kind: "key", Collection: func(p *types.Project) *[]types.Key { return &p.Keys }, ID: func(v types.Key) string { return v.ID }, SetAction: func(v *types.Key, a common.Action) { v.OnDeploy = a }, Deployed: func(p *types.Project, id string) bool { return keyExistsInState(p.Keys, id) }},
	}
}
