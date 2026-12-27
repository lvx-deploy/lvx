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

package lvxauth

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestAllowlistStoreSwap(t *testing.T) {
	store := NewAllowlistStore(&Allowlist{
		Revision: 1,
		Endpoints: []EndpointRule{{
			EndpointID: "ept", PathPrefix: "/", RequireAuth: true,
			Keys: []KeyRule{{KeyID: "k1", Token: "lvx_oldtoken", RateLimitPerMin: 100}},
		}},
	})
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(upstream.Close)
	h := newTestHandlerStore(t, upstream.URL, store, NewRateLimiter())

	req := httptest.NewRequest(http.MethodGet, "/v1", nil)
	req.Header.Set("Authorization", "Bearer lvx_oldtoken")
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("old token status=%d", rr.Code)
	}

	store.Store(&Allowlist{
		Revision: 2,
		Endpoints: []EndpointRule{{
			EndpointID: "ept", PathPrefix: "/", RequireAuth: true,
			Keys: []KeyRule{{KeyID: "k1", Token: "lvx_newtoken", RateLimitPerMin: 100}},
		}},
	})

	req = httptest.NewRequest(http.MethodGet, "/v1", nil)
	req.Header.Set("Authorization", "Bearer lvx_oldtoken")
	assertJSONAuthError(t, h, req, http.StatusUnauthorized, "authentication_error")

	req = httptest.NewRequest(http.MethodGet, "/v1", nil)
	req.Header.Set("Authorization", "Bearer lvx_newtoken")
	rr = httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("new token status=%d", rr.Code)
	}
}

func TestReloaderFailedReloadPreservesAllowlist(t *testing.T) {
	path := writeTempConfig(t, `{
  "service_id": "srv",
  "revision": 1,
  "endpoints": [{"endpoint_id":"e","path_prefix":"/","require_auth":true,"keys":[{"key_id":"k","token":"lvx_keep","rate_limit_per_min":10}]}]
}`)
	store := NewAllowlistStore(nil)
	r := NewFileReloader(store, path)
	if err := r.ForceReload(context.Background()); err != nil {
		t.Fatal(err)
	}
	if store.Load() == nil || store.Load().Endpoints[0].Keys[0].Token != "lvx_keep" {
		t.Fatal("expected initial load")
	}

	// Point at a missing file for next force reload - should fail and keep old.
	r.configPath = filepath.Join(t.TempDir(), "missing.json")
	if err := r.ForceReload(context.Background()); err == nil {
		t.Fatal("expected error")
	}
	if store.Load().Endpoints[0].Keys[0].Token != "lvx_keep" {
		t.Fatal("failed reload must preserve previous allowlist")
	}
}

func TestReloaderCloudSkipsSameRevision(t *testing.T) {
	manifest := `{
  "service_id": "srv-1",
  "revision": 5,
  "endpoints": [{"endpoint_id":"e","path_prefix":"/","require_auth":true,"keys":[{"key_id":"k","secret_arn":"arn:k","rate_limit_per_min":10}]}]
}`
	s3 := &fakeS3{body: manifest}
	sm := &fakeSecrets{tokens: map[string]string{"arn:k": "lvx_tok"}}
	store := NewAllowlistStore(nil)
	r := NewCloudReloader(store, CloudLoadConfig{Bucket: "b", ServiceID: "srv-1"}, s3, sm)
	if err := r.ForceReload(context.Background()); err != nil {
		t.Fatal(err)
	}
	if store.Revision() != 5 {
		t.Fatalf("revision=%d", store.Revision())
	}
	smCallsAfterLoad := sm.calls
	if smCallsAfterLoad < 1 {
		t.Fatal("expected initial SM resolve")
	}
	// Second Reload with same revision should no-op without more SM calls.
	if err := r.Reload(context.Background()); err != nil {
		t.Fatal(err)
	}
	if sm.calls != smCallsAfterLoad {
		t.Fatalf("same-revision poll must not call Secrets Manager again: calls=%d want %d", sm.calls, smCallsAfterLoad)
	}
}

func TestAuthRevisionWaitsForKeyResolutionAndRetriesSameRevision(t *testing.T) {
	manifest := `{"service_id":"srv-1","revision":5,"endpoints":[{"endpoint_id":"e","path_prefix":"/","require_auth":true,"keys":[{"key_id":"k","secret_arn":"arn:k"}]}]}`
	s3 := &fakeS3{body: manifest}
	secrets := &fakeSecrets{tokens: map[string]string{}}
	store := NewAllowlistStore(nil)
	reloader := NewCloudReloader(store, CloudLoadConfig{Bucket: "b", ServiceID: "srv-1"}, s3, secrets)
	if err := reloader.ForceReload(context.Background()); err != nil {
		t.Fatal(err)
	}
	if !store.Load().Incomplete || len(store.Load().Endpoints[0].Keys) != 0 {
		t.Fatal("unresolved key must be dropped and marked incomplete")
	}
	status := func() int {
		w := httptest.NewRecorder()
		localStatusHandler(&InFlight{}, store).ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/auth-revision", nil))
		return w.Code
	}
	if got := status(); got != http.StatusServiceUnavailable {
		t.Fatalf("incomplete policy acknowledged: %d", got)
	}
	secrets.tokens["arn:k"] = "test-token"
	if err := reloader.Reload(context.Background()); err != nil {
		t.Fatal(err)
	}
	if store.Load().Incomplete || len(store.Load().Endpoints[0].Keys) != 1 || status() != http.StatusOK {
		t.Fatal("same-revision retry did not load the restored key")
	}
}

func TestReloaderFilePollOnMtime(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "auth.json")
	v1 := `{
  "service_id": "srv",
  "revision": 1,
  "endpoints": [{"endpoint_id":"e","path_prefix":"/","require_auth":true,"keys":[{"key_id":"k","token":"lvx_v1token","rate_limit_per_min":10}]}]
}`
	if err := os.WriteFile(path, []byte(v1), 0o600); err != nil {
		t.Fatal(err)
	}
	store := NewAllowlistStore(nil)
	r := NewFileReloader(store, path)
	if err := r.ForceReload(context.Background()); err != nil {
		t.Fatal(err)
	}

	time.Sleep(10 * time.Millisecond) // ensure mtime advances on some FS
	v2 := `{
  "service_id": "srv",
  "revision": 2,
  "endpoints": [{"endpoint_id":"e","path_prefix":"/","require_auth":true,"keys":[{"key_id":"k","token":"lvx_v2token","rate_limit_per_min":10}]}]
}`
	if err := os.WriteFile(path, []byte(v2), 0o600); err != nil {
		t.Fatal(err)
	}
	// Bump mtime explicitly for stubborn FS clocks.
	future := time.Now().Add(2 * time.Second)
	_ = os.Chtimes(path, future, future)

	if err := r.Reload(context.Background()); err != nil {
		t.Fatal(err)
	}
	if store.Load().Endpoints[0].Keys[0].Token != "lvx_v2token" {
		t.Fatalf("token=%s", store.Load().Endpoints[0].Keys[0].Token)
	}
}

func newTestHandlerStore(t *testing.T, upstreamURL string, store *AllowlistStore, lim *RateLimiter) http.Handler {
	t.Helper()
	return NewHandler(HandlerOptions{
		Upstream:   mustParseURL(t, upstreamURL),
		Store:      store,
		HealthPath: "/health",
		Limiter:    lim,
	})
}

func mustParseURL(t *testing.T, raw string) *url.URL {
	t.Helper()
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	return u
}
