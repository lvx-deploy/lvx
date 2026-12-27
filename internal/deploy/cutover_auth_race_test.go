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
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"lvx-deploy/internal/lvxauth"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/state"
)

// Characterize both propagation windows. This is evidence of the current
// defect, not a passing uninterrupted-cutover qualification.
func TestCutoverAuthSyncCanRejectRequestsDuringRoutingPropagation(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(upstream.Close)
	target, err := url.Parse(upstream.URL)
	if err != nil {
		t.Fatal(err)
	}
	project := types.Project{
		Services:  []types.Service{{ID: "old"}, {ID: "new"}},
		Endpoints: []types.Endpoint{{ID: "endpoint", Plan: types.EndpointConfig{ServiceID: "old", PathPrefix: "/"}}},
		Keys: []types.Key{{ID: "key", Plan: types.KeyConfig{EndpointID: "endpoint"}, State: state.Key{
			Status: state.KeyStatusActive, AWS: &state.KeyAWS{SecretARN: "test-secret"},
		}}},
	}
	before := BuildServiceAuthManifests(project, time.Unix(1, 0))
	project.Endpoints[0].Plan.ServiceID = "new"
	after := BuildServiceAuthManifests(project, time.Unix(2, 0))

	// Translate the emitted manifest as a sidecar would after resolving its key.
	handler := func(manifest common.ServiceAuthManifest) http.Handler {
		allow := &lvxauth.Allowlist{ServiceID: manifest.ServiceID, Revision: manifest.Revision}
		for _, endpoint := range manifest.Endpoints {
			rule := lvxauth.EndpointRule{EndpointID: endpoint.EndpointID, PathPrefix: endpoint.PathPrefix, Hostname: endpoint.Hostname, RequireAuth: endpoint.RequireAuth}
			for _, key := range endpoint.Keys {
				rule.Keys = append(rule.Keys, lvxauth.KeyRule{KeyID: key.KeyID, Token: "test-token", RateLimitPerMin: 60})
			}
			allow.Endpoints = append(allow.Endpoints, rule)
		}
		return lvxauth.NewHandler(lvxauth.HandlerOptions{Upstream: target, Allowlist: allow})
	}
	request := func(h http.Handler) int {
		req := httptest.NewRequest(http.MethodGet, "/v1/models", nil)
		req.Header.Set("Authorization", "Bearer test-token")
		res := httptest.NewRecorder()
		h.ServeHTTP(res, req)
		return res.Code
	}
	if got := request(handler(before["old"])); got != http.StatusOK {
		t.Fatalf("old service before cutover: got %d", got)
	}
	if got := request(handler(before["new"])); got != http.StatusUnauthorized {
		t.Fatalf("new service before reload: got %d, want 401", got)
	}
	if got := request(handler(after["old"])); got != http.StatusUnauthorized {
		t.Fatalf("old service after reload while routing lags: got %d, want 401", got)
	}
	if got := request(handler(after["new"])); got != http.StatusOK {
		t.Fatalf("new service after reload: got %d", got)
	}
	// The persisted overlap makes both sides accept the same valid policy while
	// old and new ALB routing may coexist; revocation must still apply to both.
	project.Endpoints[0].State.AWS = &state.EndpointAWS{CutoverPreviousServices: []string{"old"}}
	overlap := BuildServiceAuthManifests(project, time.Unix(3, 0))
	for _, service := range []string{"old", "new"} {
		if got := request(handler(overlap[service])); got != http.StatusOK {
			t.Fatalf("service %s during overlap: got %d", service, got)
		}
	}
	project.Keys[0].OnDeploy = common.ActionDelete
	revoked := BuildServiceAuthManifests(project, time.Unix(4, 0))
	for _, service := range []string{"old", "new"} {
		if got := request(handler(revoked[service])); got != http.StatusUnauthorized {
			t.Fatalf("service %s after revocation: got %d", service, got)
		}
	}
}
