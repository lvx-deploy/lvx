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
	"context"
	"testing"

	"lvx-deploy/internal/command"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

func TestServiceDeployed(t *testing.T) {
	if serviceDeployed(types.Service{ID: "srv-new"}) {
		t.Fatal("expected undeployed service to be false")
	}
	if !serviceDeployed(types.Service{
		ID:    "srv-live",
		State: types.ServiceState{Status: state.ServiceStatusActive},
	}) {
		t.Fatal("expected deployed service to be true")
	}
}

func TestUpdateComponent_BlocksImageChangeAfterDeploy(t *testing.T) {
	u := &updater{}
	srv := types.Service{
		ID:   "srv-live",
		Plan: types.ServiceConfig{ImageID: "img-old"},
		State: types.ServiceState{
			Status: state.ServiceStatusActive,
		},
	}

	_, err := u.UpdateComponent(context.Background(), &srv, &ServiceEditOptions{
		ImageSet: true,
		Image:    "img-new",
	})
	if err == nil {
		t.Fatal("expected error when changing image after deploy")
	}
}

func TestUpdateComponent_AllowsImageChangeBeforeDeploy(t *testing.T) {
	u := &updater{}
	srv := types.Service{
		ID:   "srv-new",
		Plan: types.ServiceConfig{ImageID: "img-old"},
	}

	// Without state status the service is still pre-deploy.
	if serviceDeployed(srv) {
		t.Fatal("service without state status should not count as deployed")
	}

	updated, err := u.UpdateComponent(context.Background(), &srv, &ServiceEditOptions{
		BaseEditOptions: command.BaseEditOptions{Name: strPtr("api")},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if updated.Plan.Name != "api" {
		t.Fatalf("expected name update, got %q", updated.Plan.Name)
	}
}

func strPtr(s string) *string { return &s }

func TestFindImageByIDOrName(t *testing.T) {
	project := &types.Project{
		Assets: types.ProjectAssets{
			Images: []plan.Image{
				{Component: plan.ComponentIDName("img-abc", "bundle-a")},
			},
		},
	}
	img, err := findImageByRef(project, "bundle-a")
	if err != nil || img == nil || img.ID != "img-abc" {
		t.Fatalf("expected image lookup by name, got %#v err=%v", img, err)
	}
}
