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
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"
)

func TestHandlerPreAuthRateLimitWithoutToken(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("upstream should not be called")
	}))
	t.Cleanup(upstream.Close)

	u, err := url.Parse(upstream.URL)
	if err != nil {
		t.Fatal(err)
	}
	limiter := NewRateLimiter()
	fixed := time.Unix(1_700_000_000, 0)
	limiter.now = func() time.Time { return fixed }

	h := NewHandler(HandlerOptions{
		Upstream:               u,
		PreAuthRateLimitPerMin: 2,
		Allowlist: &Allowlist{
			Endpoints: []EndpointRule{{
				EndpointID: "ept", PathPrefix: "/", RequireAuth: true,
				Keys: []KeyRule{{KeyID: "k", Token: "lvx_testtoken", RateLimitPerMin: 1000}},
			}},
		},
		Limiter: limiter,
	})

	for i := 0; i < 2; i++ {
		req := httptest.NewRequest(http.MethodGet, "/v1", nil)
		rr := httptest.NewRecorder()
		h.ServeHTTP(rr, req)
		if rr.Code != http.StatusUnauthorized {
			t.Fatalf("req %d status=%d", i, rr.Code)
		}
	}
	req := httptest.NewRequest(http.MethodGet, "/v1", nil)
	assertJSONAuthError(t, h, req, http.StatusTooManyRequests, "pre_auth_rate_limit_error")
}

func TestHandlerFailedAuthRateLimit(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("upstream should not be called")
	}))
	t.Cleanup(upstream.Close)

	u, err := url.Parse(upstream.URL)
	if err != nil {
		t.Fatal(err)
	}
	limiter := NewRateLimiter()
	fixed := time.Unix(1_700_000_000, 0)
	limiter.now = func() time.Time { return fixed }

	h := NewHandler(HandlerOptions{
		Upstream:                  u,
		PreAuthRateLimitPerMin:    1000,
		FailedAuthRateLimitPerMin: 2,
		Allowlist: &Allowlist{
			Endpoints: []EndpointRule{{
				EndpointID: "ept", PathPrefix: "/", RequireAuth: true,
				Keys: []KeyRule{{KeyID: "k", Token: "lvx_testtoken", RateLimitPerMin: 1000}},
			}},
		},
		Limiter: limiter,
	})

	for i := 0; i < 2; i++ {
		req := httptest.NewRequest(http.MethodGet, "/v1", nil)
		req.Header.Set("Authorization", "Bearer wrong")
		rr := httptest.NewRecorder()
		h.ServeHTTP(rr, req)
		if rr.Code != http.StatusUnauthorized {
			t.Fatalf("req %d status=%d", i, rr.Code)
		}
	}
	req := httptest.NewRequest(http.MethodGet, "/v1", nil)
	req.Header.Set("Authorization", "Bearer wrong")
	assertJSONAuthError(t, h, req, http.StatusTooManyRequests, "failed_auth_rate_limit_error")
}

func TestHandlerPerKeyLimitAfterPreAuth(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(upstream.Close)

	u, err := url.Parse(upstream.URL)
	if err != nil {
		t.Fatal(err)
	}
	limiter := NewRateLimiter()
	fixed := time.Unix(1_700_000_000, 0)
	limiter.now = func() time.Time { return fixed }

	h := NewHandler(HandlerOptions{
		Upstream:               u,
		PreAuthRateLimitPerMin: 1000,
		Allowlist: &Allowlist{
			Endpoints: []EndpointRule{{
				EndpointID: "ept", PathPrefix: "/", RequireAuth: true,
				Keys: []KeyRule{{KeyID: "key-1", Token: "lvx_testtoken", RateLimitPerMin: 2}},
			}},
		},
		Limiter: limiter,
	})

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
	assertJSONAuthError(t, h, req, http.StatusTooManyRequests, "rate_limit_error")
}

func TestHandlerPublicRouteManifestRateLimit(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(upstream.Close)

	u, err := url.Parse(upstream.URL)
	if err != nil {
		t.Fatal(err)
	}
	limiter := NewRateLimiter()
	fixed := time.Unix(1_700_000_000, 0)
	limiter.now = func() time.Time { return fixed }

	h := NewHandler(HandlerOptions{
		Upstream: u,
		Allowlist: &Allowlist{
			Endpoints: []EndpointRule{{
				EndpointID:            "ept",
				PathPrefix:            "/public",
				RequireAuth:           false,
				PublicRateLimitPerMin: 2,
			}},
		},
		Limiter: limiter,
	})

	for i := 0; i < 2; i++ {
		req := httptest.NewRequest(http.MethodGet, "/public/x", nil)
		rr := httptest.NewRecorder()
		h.ServeHTTP(rr, req)
		if rr.Code != http.StatusOK {
			t.Fatalf("req %d status=%d", i, rr.Code)
		}
	}
	req := httptest.NewRequest(http.MethodGet, "/public/x", nil)
	assertJSONAuthError(t, h, req, http.StatusTooManyRequests, "pre_auth_rate_limit_error")
}

func TestHandlerPublicRouteIPLimit(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(upstream.Close)

	u, err := url.Parse(upstream.URL)
	if err != nil {
		t.Fatal(err)
	}
	limiter := NewRateLimiter()
	fixed := time.Unix(1_700_000_000, 0)
	limiter.now = func() time.Time { return fixed }

	h := NewHandler(HandlerOptions{
		Upstream:                u,
		PublicIPRateLimitPerMin: 2,
		Allowlist: &Allowlist{
			Endpoints: []EndpointRule{{
				EndpointID: "ept", PathPrefix: "/public", RequireAuth: false,
			}},
		},
		Limiter: limiter,
	})

	for i := 0; i < 2; i++ {
		req := httptest.NewRequest(http.MethodGet, "/public/x", nil)
		rr := httptest.NewRecorder()
		h.ServeHTTP(rr, req)
		if rr.Code != http.StatusOK {
			t.Fatalf("req %d status=%d", i, rr.Code)
		}
	}
	req := httptest.NewRequest(http.MethodGet, "/public/x", nil)
	assertJSONAuthError(t, h, req, http.StatusTooManyRequests, "pre_auth_rate_limit_error")
}
