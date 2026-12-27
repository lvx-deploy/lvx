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
	"strings"
	"testing"

	"lvx-deploy/internal/types"
)

func TestValidateUniqueRoute(t *testing.T) {
	project := types.Project{
		Endpoints: []types.Endpoint{
			{
				ID: "ept-1",
				Plan: types.EndpointConfig{
					Name:       "public",
					Hostname:   "api.example.com",
					PathPrefix: "/v1",
				},
			},
			{
				ID: "ept-2",
				Plan: types.EndpointConfig{
					Name:       "internal",
					Hostname:   "api.example.com",
					PathPrefix: "/v2",
				},
			},
		},
	}

	tests := []struct {
		name       string
		hostname   string
		pathPrefix string
		excludeID  string
		wantErr    bool
	}{
		{
			name:       "unique route",
			hostname:   "other.example.com",
			pathPrefix: "/v1",
		},
		{
			name:       "same hostname different path",
			hostname:   "api.example.com",
			pathPrefix: "/v3",
		},
		{
			name:       "duplicate route",
			hostname:   "api.example.com",
			pathPrefix: "/v1",
			wantErr:    true,
		},
		{
			name:       "normalized hostname duplicate",
			hostname:   "API.Example.COM.",
			pathPrefix: "/v1/",
			wantErr:    true,
		},
		{
			name:       "exclude self",
			hostname:   "api.example.com",
			pathPrefix: "/v1",
			excludeID:  "ept-1",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := validateUniqueRoute(project, tt.hostname, tt.pathPrefix, tt.excludeID)
			if tt.wantErr && err == nil {
				t.Fatal("expected error")
			}
			if !tt.wantErr && err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
		})
	}
}

func TestAdderValidateCanAdd_RejectsDuplicateRoute(t *testing.T) {
	project := types.Project{
		Endpoints: []types.Endpoint{
			{
				ID: "ept-1",
				Plan: types.EndpointConfig{
					Name:       "public",
					Hostname:   "",
					PathPrefix: "/",
				},
			},
		},
	}

	err := (&adder{}).ValidateCanAdd(project, types.Endpoint{
		ID: "ept-new",
		Plan: types.EndpointConfig{
			Name:       "other",
			Hostname:   "",
			PathPrefix: "/",
		},
	})
	if err == nil || !strings.Contains(err.Error(), "path prefix") {
		t.Fatalf("expected duplicate route error, got %v", err)
	}
}

func TestUpdaterValidateCanUpdate_RejectsDuplicateRoute(t *testing.T) {
	project := types.Project{
		Endpoints: []types.Endpoint{
			{
				ID: "ept-1",
				Plan: types.EndpointConfig{
					Name:       "public",
					Hostname:   "api.example.com",
					PathPrefix: "/v1",
				},
			},
			{
				ID: "ept-2",
				Plan: types.EndpointConfig{
					Name:       "staging",
					Hostname:   "staging.example.com",
					PathPrefix: "/",
				},
			},
		},
	}

	endpoint := types.Endpoint{
		ID: "ept-2",
		Plan: types.EndpointConfig{
			Name:       "staging",
			Hostname:   "api.example.com",
			PathPrefix: "/v1",
		},
	}

	err := (&updater{}).ValidateCanUpdate(project, &endpoint, endpoint.ID)
	if err == nil || !strings.Contains(err.Error(), "already exists") {
		t.Fatalf("expected duplicate route error, got %v", err)
	}
}
