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

package endpoint

import (
	"context"
	"testing"

	"lvx-deploy/internal/command"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/state"
)

func TestEndpointDeployed(t *testing.T) {
	if endpointDeployed(types.Endpoint{ID: "ept-new"}) {
		t.Fatal("expected undeployed endpoint to be false")
	}
	if !endpointDeployed(types.Endpoint{
		ID:    "ept-live",
		State: state.Endpoint{Status: state.EndpointStatusActive},
	}) {
		t.Fatal("expected deployed endpoint to be true")
	}
}

func TestUpdateComponent_BlocksRoutingFieldsAfterDeploy(t *testing.T) {
	u := &updater{}
	endpoint := types.Endpoint{
		ID: "ept-live",
		Plan: types.EndpointConfig{
			Name:       "public",
			Hostname:   "api.example.com",
			PathPrefix: "/v1",
		},
		State: state.Endpoint{Status: state.EndpointStatusActive},
	}

	tests := []struct {
		name string
		opts *EndpointEditOptions
	}{
		{
			name: "hostname",
			opts: &EndpointEditOptions{Hostname: strPtr("")},
		},
		{
			name: "path prefix",
			opts: &EndpointEditOptions{PathPrefix: strPtr("/")},
		},
		{
			name: "name and hostname",
			opts: &EndpointEditOptions{
				BaseEditOptions: command.BaseEditOptions{Name: strPtr("renamed")},
				Hostname:        strPtr("api.new.com"),
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := u.UpdateComponent(context.Background(), &endpoint, tt.opts)
			if err == nil {
				t.Fatal("expected error when changing routing fields after deploy")
			}
		})
	}
}

func TestUpdateComponent_AllowsNameDescAfterDeploy(t *testing.T) {
	u := &updater{}
	endpoint := types.Endpoint{
		ID: "ept-live",
		Plan: types.EndpointConfig{
			Name:       "public",
			Hostname:   "api.example.com",
			PathPrefix: "/v1",
		},
		State: state.Endpoint{Status: state.EndpointStatusActive},
	}

	updated, err := u.UpdateComponent(context.Background(), &endpoint, &EndpointEditOptions{
		BaseEditOptions: command.BaseEditOptions{
			Name: strPtr("public-api"),
			Desc: strPtr("Primary API"),
		},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	got := updated
	if got.Plan.Name != "public-api" {
		t.Fatalf("expected name update, got %q", got.Plan.Name)
	}
	if got.Plan.Desc != "Primary API" {
		t.Fatalf("expected desc update, got %q", got.Plan.Desc)
	}
	if got.Plan.Hostname != "api.example.com" {
		t.Fatalf("expected hostname unchanged, got %q", got.Plan.Hostname)
	}
	if got.Plan.PathPrefix != "/v1" {
		t.Fatalf("expected path prefix unchanged, got %q", got.Plan.PathPrefix)
	}
}

func TestUpdateComponent_AllowsRoutingFieldsBeforeDeploy(t *testing.T) {
	u := &updater{}
	endpoint := types.Endpoint{
		ID: "ept-new",
		Plan: types.EndpointConfig{
			Name:       "public",
			Hostname:   "api.example.com",
			PathPrefix: "/v1",
		},
	}

	updated, err := u.UpdateComponent(context.Background(), &endpoint, &EndpointEditOptions{
		Hostname:   strPtr(""),
		PathPrefix: strPtr("/v2"),
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	got := updated
	if got.Plan.Hostname != "" {
		t.Fatalf("expected cleared hostname, got %q", got.Plan.Hostname)
	}
	if got.Plan.PathPrefix != "/v2" {
		t.Fatalf("expected updated path prefix, got %q", got.Plan.PathPrefix)
	}
}

func TestUpdateComponent_AllowsAuthChangesAfterDeploy(t *testing.T) {
	u := &updater{}
	endpoint := types.Endpoint{
		ID: "ept-live",
		Plan: types.EndpointConfig{
			Name:        "api",
			RequireAuth: new(true),
		},
		State: state.Endpoint{Status: state.EndpointStatusActive},
	}

	updated, err := u.UpdateComponent(context.Background(), &endpoint, &EndpointEditOptions{
		RequireAuth: boolPtr(false),
	})
	if err != nil {
		t.Fatalf("unexpected error toggling public after deploy: %v", err)
	}
	got := updated
	if got.RequiresAuth() {
		t.Fatal("expected anonymous access")
	}

	updated, err = u.UpdateComponent(context.Background(), got, &EndpointEditOptions{
		RequireAuth: boolPtr(true),
	})
	if err != nil {
		t.Fatalf("unexpected error clearing public after deploy: %v", err)
	}
	got = updated
	if !got.RequiresAuth() {
		t.Fatal("expected authentication")
	}
}

func strPtr(s string) *string { return &s }

func boolPtr(b bool) *bool { return &b }
