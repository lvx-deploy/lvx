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
	"strings"
	"testing"

	"lvx-deploy/internal/clioutput"
	"lvx-deploy/internal/types"
)

func TestDeriveCompanionKeyName(t *testing.T) {
	endpoint := types.Endpoint{Plan: types.EndpointConfig{Name: "public-api"}}
	service := types.Service{ID: "srv-1", Plan: types.ServiceConfig{Name: "my-service"}}

	if got := deriveCompanionKeyName(endpoint, service, "custom"); got != "custom" {
		t.Fatalf("explicit key name = %q, want custom", got)
	}
	if got := deriveCompanionKeyName(endpoint, service, ""); got != "public-api-key" {
		t.Fatalf("endpoint name derived = %q, want public-api-key", got)
	}

	unnamedEndpoint := types.Endpoint{Plan: types.EndpointConfig{}}
	if got := deriveCompanionKeyName(unnamedEndpoint, service, ""); got != "my-service-key" {
		t.Fatalf("service name derived = %q, want my-service-key", got)
	}

	unnamedService := types.Service{ID: "srv-1", Plan: types.ServiceConfig{}}
	if got := deriveCompanionKeyName(unnamedEndpoint, unnamedService, ""); got != "" {
		t.Fatalf("empty derived name = %q, want empty", got)
	}
}

func TestValidateAddFlags_WithKeyPublicConflict(t *testing.T) {
	v := &flagValidator{}
	errs := v.ValidateAddFlags(context.Background(), &EndpointAddOptions{
		WithKey:     WithKeyOption{enabled: true},
		RequireAuth: false,
	})
	if len(errs) == 0 {
		t.Fatal("expected validation error for --with-key with --require-auth false")
	}
	if !strings.Contains(errs[0], "with-key") {
		t.Fatalf("unexpected error: %q", errs[0])
	}
}

func TestEndpointPostMessages_WithKeyPlanned(t *testing.T) {
	msgs := endpointPostMessages(types.Endpoint{
		Plan: types.EndpointConfig{Name: "api"},
	}, true)
	if len(msgs) != 1 {
		t.Fatalf("expected hostname hint only when key is planned, got %d messages", len(msgs))
	}
	if msgs[0].Code != clioutput.WarnEndpointNoHostname {
		t.Fatalf("unexpected hint code %q", msgs[0].Code)
	}
	if !strings.Contains(msgs[0].Details, "Endpoint api") {
		t.Fatalf("expected endpoint ref in details, got %q", msgs[0].Details)
	}
}

func TestHandlerAddCompanions(t *testing.T) {
	h := &Handler{}
	project := &types.Project{
		Services: []types.Service{{
			ID:   "srv-abc",
			Plan: types.ServiceConfig{Name: "infer"},
		}},
	}
	endpoint := types.Endpoint{
		ID:   "ept-xyz",
		Plan: types.EndpointConfig{ServiceID: "srv-abc"},
	}
	companions, err := h.AddCompanions(project, endpoint, &EndpointAddOptions{
		WithKey: WithKeyOption{enabled: true},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(companions) != 1 {
		t.Fatalf("expected one companion, got %d", len(companions))
	}
	key := companions[0].Key
	if key.Plan.Name != "infer-key" {
		t.Fatalf("key name = %q, want infer-key", key.Plan.Name)
	}
	if key.Plan.EndpointID != "ept-xyz" {
		t.Fatalf("endpoint id = %q", key.Plan.EndpointID)
	}
}
