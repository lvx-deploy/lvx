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

package deploy

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
	plantypes "lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

func TestBuildServiceAuthManifests_AuthRequiredEmptyKeys(t *testing.T) {
	now := time.Date(2026, 8, 15, 5, 0, 0, 0, time.UTC)
	project := types.Project{
		Services: []types.Service{{
			ID: "srv-1",
		}},
		Endpoints: []types.Endpoint{{
			ID: "ept-1",
			Plan: types.EndpointConfig{
				Name:       "api",
				ServiceID:  "srv-1",
				PathPrefix: "/v1",
			},
		}},
	}

	got := BuildServiceAuthManifests(project, now)
	m, ok := got["srv-1"]
	if !ok {
		t.Fatal("expected manifest for srv-1")
	}
	if m.Revision != now.UnixMilli() {
		t.Fatalf("revision = %d, want %d", m.Revision, now.UnixMilli())
	}
	if m.UpdatedAt != "2026-08-15T05:00:00Z" {
		t.Fatalf("updated_at = %q", m.UpdatedAt)
	}
	if len(m.Endpoints) != 1 {
		t.Fatalf("endpoints = %d", len(m.Endpoints))
	}
	rule := m.Endpoints[0]
	if !rule.RequireAuth {
		t.Fatal("expected require_auth true")
	}
	if rule.Keys == nil || len(rule.Keys) != 0 {
		t.Fatalf("keys = %#v, want empty non-nil slice", rule.Keys)
	}
}

func TestBuildServiceAuthManifests_PublicWithKeys(t *testing.T) {
	now := time.Now().UTC()
	project := types.Project{
		Services: []types.Service{{
			ID: "srv-1",
		}},
		Endpoints: []types.Endpoint{{
			ID: "ept-1",
			Plan: types.EndpointConfig{
				ServiceID:   "srv-1",
				RequireAuth: new(false),
			},
		}},
		Keys: []types.Key{{
			ID: "key-1",
			Plan: types.KeyConfig{
				EndpointID:      "ept-1",
				RateLimitPerMin: 120,
			},
			State: state.Key{
				Status: state.KeyStatusActive,
				AWS:    &state.KeyAWS{SecretARN: "arn:aws:secretsmanager:us-east-1:123:secret:k1"},
			},
		}},
	}

	got := BuildServiceAuthManifests(project, now)
	rule := got["srv-1"].Endpoints[0]
	if rule.RequireAuth {
		t.Fatal("public endpoint must have require_auth false")
	}
	if len(rule.Keys) != 1 {
		t.Fatalf("keys = %d", len(rule.Keys))
	}
	if rule.Keys[0].RateLimitPerMin != 120 {
		t.Fatalf("rate_limit_per_min = %d", rule.Keys[0].RateLimitPerMin)
	}
	if rule.Keys[0].SecretARN == "" {
		t.Fatal("secret_arn must be set")
	}
}

func TestBuildServiceAuthManifests_EndpointRetargetMovesRuleBetweenServices(t *testing.T) {
	now := time.Now().UTC()
	project := types.Project{
		Services: []types.Service{
			{ID: "srv-old"},
			{ID: "srv-new"},
		},
		Endpoints: []types.Endpoint{{
			ID:   "ept-1",
			Plan: types.EndpointConfig{ServiceID: "srv-new", PathPrefix: "/"},
		}},
		Keys: []types.Key{{
			ID:   "key-1",
			Plan: types.KeyConfig{EndpointID: "ept-1", RateLimitPerMin: 60},
			State: state.Key{
				Status: state.KeyStatusActive,
				AWS:    &state.KeyAWS{SecretARN: "arn:secret:key-1"},
			},
		}},
	}

	got := BuildServiceAuthManifests(project, now)
	if len(got["srv-old"].Endpoints) != 0 {
		t.Fatalf("old service endpoints = %#v, want empty", got["srv-old"].Endpoints)
	}
	if len(got["srv-new"].Endpoints) != 1 {
		t.Fatalf("new service endpoints = %d, want 1", len(got["srv-new"].Endpoints))
	}
	if got["srv-new"].Endpoints[0].EndpointID != "ept-1" {
		t.Fatalf("endpoint_id = %q", got["srv-new"].Endpoints[0].EndpointID)
	}
}

func TestBuildServiceAuthManifests_MultiEndpointSameService(t *testing.T) {
	now := time.Now().UTC()
	project := types.Project{
		Services: []types.Service{{
			ID: "srv-1",
		}},
		Endpoints: []types.Endpoint{
			{ID: "ept-a", Plan: types.EndpointConfig{ServiceID: "srv-1", PathPrefix: "/a"}},
			{ID: "ept-b", Plan: types.EndpointConfig{ServiceID: "srv-1", PathPrefix: "/b"}},
		},
		Keys: []types.Key{{
			ID:   "key-a",
			Plan: types.KeyConfig{EndpointID: "ept-a", RateLimitPerMin: 60},
			State: state.Key{
				Status: state.KeyStatusActive,
				AWS:    &state.KeyAWS{SecretARN: "arn:secret:a"},
			},
		}},
	}

	got := BuildServiceAuthManifests(project, now)
	if len(got["srv-1"].Endpoints) != 2 {
		t.Fatalf("endpoints = %d, want 2", len(got["srv-1"].Endpoints))
	}
}

func TestBuildServiceAuthManifests_SkipsInactiveAndMissingARN(t *testing.T) {
	now := time.Now().UTC()
	project := types.Project{
		Services: []types.Service{{
			ID: "srv-1",
		}},
		Endpoints: []types.Endpoint{{
			ID:   "ept-1",
			Plan: types.EndpointConfig{ServiceID: "srv-1"},
		}},
		Keys: []types.Key{
			{
				ID:   "key-revoked",
				Plan: types.KeyConfig{EndpointID: "ept-1", RateLimitPerMin: 60},
				State: state.Key{
					Status: state.KeyStatusRevoked,
					AWS:    &state.KeyAWS{SecretARN: "arn:secret:revoked"},
				},
			},
			{
				ID:   "key-no-arn",
				Plan: types.KeyConfig{EndpointID: "ept-1", RateLimitPerMin: 60},
				State: state.Key{
					Status: state.KeyStatusActive,
				},
			},
			{
				ID:       "key-delete",
				OnDeploy: common.ActionDelete,
				Plan:     types.KeyConfig{EndpointID: "ept-1", RateLimitPerMin: 60},
				State: state.Key{
					Status: state.KeyStatusActive,
					AWS:    &state.KeyAWS{SecretARN: "arn:secret:delete"},
				},
			},
		},
	}

	got := BuildServiceAuthManifests(project, now)
	if len(got["srv-1"].Endpoints[0].Keys) != 0 {
		t.Fatalf("keys = %#v, want none", got["srv-1"].Endpoints[0].Keys)
	}
}

func TestBuildServiceAuthManifests_SkipsDeleteEndpoints(t *testing.T) {
	now := time.Now().UTC()
	project := types.Project{
		Endpoints: []types.Endpoint{{
			ID:       "ept-gone",
			OnDeploy: common.ActionDelete,
			Plan:     types.EndpointConfig{ServiceID: "srv-1"},
		}},
	}

	got := BuildServiceAuthManifests(project, now)
	if len(got) != 0 {
		t.Fatalf("got %#v, want empty", got)
	}
}

func TestBuildServiceAuthManifests_ServiceWithoutEndpoints(t *testing.T) {
	now := time.Date(2026, 8, 16, 4, 0, 0, 0, time.UTC)
	project := types.Project{
		Services: []types.Service{{
			ID: "srv-urb7e6b5",
		}},
	}

	got := BuildServiceAuthManifests(project, now)
	m, ok := got["srv-urb7e6b5"]
	if !ok {
		t.Fatal("expected manifest for endpoint-less service")
	}
	if m.ServiceID != "srv-urb7e6b5" {
		t.Fatalf("service_id = %q", m.ServiceID)
	}
	if m.Endpoints == nil || len(m.Endpoints) != 0 {
		t.Fatalf("endpoints = %#v, want empty non-nil slice", m.Endpoints)
	}
}

func TestBuildServiceAuthManifests_SkipsDeleteServices(t *testing.T) {
	now := time.Now().UTC()
	project := types.Project{
		Services: []types.Service{{
			ID:       "srv-gone",
			OnDeploy: common.ActionDelete,
		}},
	}

	got := BuildServiceAuthManifests(project, now)
	if len(got) != 0 {
		t.Fatalf("got %#v, want empty", got)
	}
}

func TestBuildServiceAuthManifests_DeletedEndpointOnlyServiceGetsEmptyEndpoints(t *testing.T) {
	now := time.Now().UTC()
	project := types.Project{
		Services: []types.Service{{
			ID: "srv-1",
		}},
		Endpoints: []types.Endpoint{{
			ID:       "ept-gone",
			OnDeploy: common.ActionDelete,
			Plan:     types.EndpointConfig{ServiceID: "srv-1"},
		}},
	}

	got := BuildServiceAuthManifests(project, now)
	m, ok := got["srv-1"]
	if !ok {
		t.Fatal("expected manifest for srv-1")
	}
	if len(m.Endpoints) != 0 {
		t.Fatalf("endpoints = %#v, want empty", m.Endpoints)
	}
}

func TestBuildServiceAuthManifests_UsageLogging(t *testing.T) {
	now := time.Date(2026, 8, 15, 5, 0, 0, 0, time.UTC)
	off, on := false, true
	project := types.Project{
		Services: []types.Service{
			{ID: "srv-default"},
			{ID: "srv-on", Plan: types.ServiceConfig{Logging: plantypes.ServiceLogging{Usage: plantypes.UsageLogging{Enabled: &on}}}},
			{ID: "srv-off", Plan: types.ServiceConfig{Logging: plantypes.ServiceLogging{Usage: plantypes.UsageLogging{Enabled: &off}}}},
		},
	}
	got := BuildServiceAuthManifests(project, now)
	for id, want := range map[string]bool{"srv-default": true, "srv-on": true, "srv-off": false} {
		if got[id].UsageLogging != want {
			t.Errorf("%s usage_logging = %v, want %v", id, got[id].UsageLogging, want)
		}
	}

	raw, err := json.Marshal(got["srv-off"])
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `"usage_logging":false`) {
		t.Fatalf("manifest JSON = %s, want explicit usage_logging:false", raw)
	}
}
