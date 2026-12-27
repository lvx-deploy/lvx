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
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestLoadAllowlistFileIgnoresMissingToken(t *testing.T) {
	path := writeTempConfig(t, `{
  "service_id": "srv-local",
  "revision": 1,
  "endpoints": [
    {
      "endpoint_id": "ept-1",
      "path_prefix": "/v1",
      "hostname": "",
      "require_auth": true,
      "keys": [
        {"key_id": "key-1", "secret_arn": "arn:aws:secretsmanager:x", "rate_limit_per_min": 60},
        {"key_id": "key-2", "token": "lvx_testtoken", "rate_limit_per_min": 10}
      ]
    }
  ]
}`)
	al, err := LoadAllowlistFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(al.Endpoints) != 1 {
		t.Fatalf("endpoints=%d", len(al.Endpoints))
	}
	if len(al.Endpoints[0].Keys) != 1 {
		t.Fatalf("keys=%d want 1 (tokenless ignored)", len(al.Endpoints[0].Keys))
	}
	if al.Endpoints[0].Keys[0].KeyID != "key-2" {
		t.Fatalf("key=%s", al.Endpoints[0].Keys[0].KeyID)
	}
}

func TestMatchEndpointPathAndHostname(t *testing.T) {
	al := &Allowlist{
		Endpoints: []EndpointRule{
			{EndpointID: "root", PathPrefix: "/", Hostname: "", RequireAuth: false},
			{EndpointID: "v1", PathPrefix: "/v1", Hostname: "", RequireAuth: true},
			{EndpointID: "api", PathPrefix: "/v1", Hostname: "api.example.com", RequireAuth: true},
		},
	}
	if got := al.MatchEndpoint("anything", "/v1/models"); got == nil || got.EndpointID != "v1" {
		t.Fatalf("empty host + /v1 got %#v", got)
	}
	if got := al.MatchEndpoint("api.example.com:443", "/v1/chat"); got == nil || got.EndpointID != "api" {
		t.Fatalf("hostname preference got %#v", got)
	}
	if got := al.MatchEndpoint("x", "/other"); got == nil || got.EndpointID != "root" {
		t.Fatalf("root fallback got %#v", got)
	}
	if got := al.MatchEndpoint("x", "/v1x"); got == nil || got.EndpointID != "root" {
		t.Fatalf("/v1 must not match /v1x as prefix; got %#v", got)
	}
}

func TestHandlerHealthBypass(t *testing.T) {
	var hits int
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		if r.URL.Path != "/health" {
			t.Errorf("unexpected path %q", r.URL.Path)
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("upstream-body"))
	}))
	t.Cleanup(upstream.Close)

	h := newTestHandler(t, upstream.URL, &Allowlist{
		Endpoints: []EndpointRule{{
			EndpointID: "ept", PathPrefix: "/", RequireAuth: true,
			Keys: []KeyRule{{KeyID: "k", Token: "lvx_testtoken", RateLimitPerMin: 60}},
		}},
	}, NewRateLimiter())

	req := httptest.NewRequest(http.MethodGet, "/health", nil)
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rr.Code, rr.Body.String())
	}
	if rr.Body.String() != "ok\n" {
		t.Fatalf("body=%q want local ok (not reverse-proxied)", rr.Body.String())
	}
	if hits != 1 {
		t.Fatalf("upstream hits=%d want 1", hits)
	}

	// Positive cache: second ALB-style probe must not hit upstream again.
	rr2 := httptest.NewRecorder()
	h.ServeHTTP(rr2, httptest.NewRequest(http.MethodGet, "/health", nil))
	if rr2.Code != http.StatusOK {
		t.Fatalf("cached status=%d", rr2.Code)
	}
	if hits != 1 {
		t.Fatalf("cached upstream hits=%d want 1", hits)
	}
}

func TestHandlerHealthUpstreamDown(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	t.Cleanup(upstream.Close)

	h := newTestHandler(t, upstream.URL, &Allowlist{
		Endpoints: []EndpointRule{{
			EndpointID: "ept", PathPrefix: "/", RequireAuth: false,
		}},
	}, nil)

	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/health", nil))
	if rr.Code != http.StatusServiceUnavailable {
		t.Fatalf("status=%d body=%s", rr.Code, rr.Body.String())
	}
}

func TestHandlerHealthNoAuthRequired(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(upstream.Close)

	h := newTestHandler(t, upstream.URL, &Allowlist{
		Endpoints: []EndpointRule{{
			EndpointID: "ept", PathPrefix: "/", RequireAuth: true,
			Keys: []KeyRule{},
		}},
	}, nil)

	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/health", nil))
	if rr.Code != http.StatusOK {
		t.Fatalf("health must bypass auth; status=%d", rr.Code)
	}
}

func TestHandlerAuthCases(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("proxied:" + r.URL.Path))
	}))
	t.Cleanup(upstream.Close)

	al := &Allowlist{
		Endpoints: []EndpointRule{
			{
				EndpointID: "auth", PathPrefix: "/v1", Hostname: "", RequireAuth: true,
				Keys: []KeyRule{{KeyID: "key-1", Token: "lvx_testtoken", RateLimitPerMin: 1000}},
			},
			{
				EndpointID: "public", PathPrefix: "/public", Hostname: "", RequireAuth: false,
			},
			{
				EndpointID: "empty", PathPrefix: "/empty", Hostname: "", RequireAuth: true,
				Keys: []KeyRule{},
			},
		},
	}
	h := newTestHandler(t, upstream.URL, al, NewRateLimiter())

	t.Run("valid bearer", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/v1/models", nil)
		req.Header.Set("Authorization", "Bearer lvx_testtoken")
		rr := httptest.NewRecorder()
		h.ServeHTTP(rr, req)
		if rr.Code != http.StatusOK || rr.Body.String() != "proxied:/models" {
			t.Fatalf("status=%d body=%s", rr.Code, rr.Body.String())
		}
	})

	t.Run("missing bearer", func(t *testing.T) {
		assertJSONAuthError(t, h, httptest.NewRequest(http.MethodGet, "/v1/models", nil), http.StatusUnauthorized, "authentication_error")
	})

	t.Run("wrong bearer", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/v1/models", nil)
		req.Header.Set("Authorization", "Bearer wrong_token_here")
		assertJSONAuthError(t, h, req, http.StatusUnauthorized, "authentication_error")
	})

	t.Run("empty keys", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/empty", nil)
		req.Header.Set("Authorization", "Bearer lvx_testtoken")
		assertJSONAuthError(t, h, req, http.StatusUnauthorized, "authentication_error")
	})

	t.Run("public no bearer", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/public/x", nil)
		rr := httptest.NewRecorder()
		h.ServeHTTP(rr, req)
		if rr.Code != http.StatusOK || rr.Body.String() != "proxied:/x" {
			t.Fatalf("status=%d body=%s", rr.Code, rr.Body.String())
		}
	})

	t.Run("no matching rule", func(t *testing.T) {
		assertJSONAuthError(t, h, httptest.NewRequest(http.MethodGet, "/other", nil), http.StatusUnauthorized, "authentication_error")
	})
}

func TestUpstreamPath(t *testing.T) {
	tests := []struct {
		prefix string
		path   string
		want   string
	}{
		{prefix: "/", path: "/v1/chat/completions", want: "/v1/chat/completions"},
		{prefix: "/huzzah", path: "/huzzah/v1/chat/completions", want: "/v1/chat/completions"},
		{prefix: "/huzzah", path: "/huzzah", want: "/"},
		{prefix: "/v1", path: "/v1/models", want: "/models"},
		{prefix: "/public", path: "/public/x", want: "/x"},
	}
	for _, tt := range tests {
		if got := upstreamPath(tt.prefix, tt.path); got != tt.want {
			t.Fatalf("upstreamPath(%q, %q)=%q want %q", tt.prefix, tt.path, got, tt.want)
		}
	}
}

func TestHandlerStripsPathPrefix(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("proxied:" + r.URL.Path))
	}))
	t.Cleanup(upstream.Close)

	h := newTestHandler(t, upstream.URL, &Allowlist{
		Endpoints: []EndpointRule{{
			EndpointID: "ept", PathPrefix: "/huzzah", RequireAuth: true,
			Keys: []KeyRule{{KeyID: "k", Token: "lvx_testtoken", RateLimitPerMin: 60}},
		}},
	}, NewRateLimiter())

	req := httptest.NewRequest(http.MethodPost, "/huzzah/v1/chat/completions", nil)
	req.Header.Set("Authorization", "Bearer lvx_testtoken")
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK || rr.Body.String() != "proxied:/v1/chat/completions" {
		t.Fatalf("status=%d body=%s", rr.Code, rr.Body.String())
	}
}

func TestHandlerRateLimit(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(upstream.Close)

	limiter := NewRateLimiter()
	fixed := time.Unix(1_700_000_000, 0)
	limiter.now = func() time.Time { return fixed }

	al := &Allowlist{
		Endpoints: []EndpointRule{{
			EndpointID: "ept", PathPrefix: "/", RequireAuth: true,
			Keys: []KeyRule{{KeyID: "key-1", Token: "lvx_testtoken", RateLimitPerMin: 2}},
		}},
	}
	h := newTestHandler(t, upstream.URL, al, limiter)

	for i := 0; i < 2; i++ {
		req := httptest.NewRequest(http.MethodGet, "/v1", nil)
		req.Header.Set("Authorization", "Bearer lvx_testtoken")
		rr := httptest.NewRecorder()
		h.ServeHTTP(rr, req)
		if rr.Code != http.StatusOK {
			t.Fatalf("req %d status=%d", i, rr.Code)
		}
	}
	req := httptest.NewRequest(http.MethodGet, "/v1", nil)
	req.Header.Set("Authorization", "Bearer lvx_testtoken")
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	assertJSONAuthErrorResponse(t, rr, http.StatusTooManyRequests, "rate_limit_error")
	if got := rr.Header().Get("Retry-After"); got == "" {
		t.Fatal("expected Retry-After on per-key 429")
	}
}

func TestParseConfigRequiresConfig(t *testing.T) {
	t.Setenv("LVX_AUTH_CONFIG", "")
	t.Setenv("LVX_BUCKET", "")
	t.Setenv("LVX_SERVICE_ID", "")
	_, err := ParseConfig([]string{"--listen", ":9"})
	if err == nil {
		t.Fatal("expected error")
	}
}

func TestParseConfigCloudMode(t *testing.T) {
	t.Setenv("LVX_AUTH_CONFIG", "")
	t.Setenv("LVX_BUCKET", "my-bucket")
	t.Setenv("LVX_SERVICE_ID", "srv-1")
	t.Setenv("LVX_REGION", "us-west-2")
	cfg, err := ParseConfig(nil)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Bucket != "my-bucket" || cfg.ServiceID != "srv-1" || cfg.Region != "us-west-2" || cfg.ConfigPath != "" {
		t.Fatalf("%+v", cfg)
	}
}

func TestParseConfigEnvDefaults(t *testing.T) {
	t.Setenv("LVX_AUTH_CONFIG", "/tmp/auth.json")
	t.Setenv("LVX_LISTEN", ":9090")
	t.Setenv("LVX_UPSTREAM", "http://127.0.0.1:9000")
	cfg, err := ParseConfig(nil)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Listen != ":9090" || cfg.Upstream != "http://127.0.0.1:9000" || cfg.ConfigPath != "/tmp/auth.json" {
		t.Fatalf("%+v", cfg)
	}
	cfg, err = ParseConfig([]string{"--listen", ":1", "--upstream", "http://127.0.0.1:2", "--config", "/x.json"})
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Listen != ":1" || cfg.Upstream != "http://127.0.0.1:2" || cfg.ConfigPath != "/x.json" {
		t.Fatalf("flags should win: %+v", cfg)
	}
}

func newTestHandler(t *testing.T, upstreamURL string, al *Allowlist, lim *RateLimiter) http.Handler {
	t.Helper()
	u, err := url.Parse(upstreamURL)
	if err != nil {
		t.Fatal(err)
	}
	return NewHandler(HandlerOptions{
		Upstream:   u,
		Allowlist:  al,
		HealthPath: "/health",
		Limiter:    lim,
	})
}

func assertJSONAuthError(t *testing.T, h http.Handler, req *http.Request, status int, errType string) {
	t.Helper()
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	assertJSONAuthErrorResponse(t, rr, status, errType)
}

func assertJSONAuthErrorResponse(t *testing.T, rr *httptest.ResponseRecorder, status int, errType string) {
	t.Helper()
	if rr.Code != status {
		t.Fatalf("status=%d want %d body=%s", rr.Code, status, rr.Body.String())
	}
	var body errorBody
	if err := json.Unmarshal(rr.Body.Bytes(), &body); err != nil {
		t.Fatalf("json: %v body=%s", err, rr.Body.String())
	}
	if body.Error.Type != errType {
		t.Fatalf("type=%q want %q", body.Error.Type, errType)
	}
}

func writeTempConfig(t *testing.T, contents string) string {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "auth.json")
	if err := os.WriteFile(path, []byte(contents), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}
