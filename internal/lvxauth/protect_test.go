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
	"strings"
	"testing"
)

func TestHandlerRejectsOversizedBody(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("upstream should not be called")
	}))
	t.Cleanup(upstream.Close)

	u, err := url.Parse(upstream.URL)
	if err != nil {
		t.Fatal(err)
	}
	h := NewHandler(HandlerOptions{
		Upstream:          u,
		MaxProxyBodyBytes: 64,
		Allowlist: &Allowlist{
			Endpoints: []EndpointRule{{
				EndpointID: "ept", PathPrefix: "/", RequireAuth: true,
				Keys: []KeyRule{{KeyID: "k", Token: "lvx_testtoken", RateLimitPerMin: 1000}},
			}},
		},
		Limiter: NewRateLimiter(),
	})

	body := strings.Repeat("a", 128)
	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(body))
	req.ContentLength = int64(len(body))
	req.Header.Set("Authorization", "Bearer lvx_testtoken")
	assertJSONAuthError(t, h, req, http.StatusRequestEntityTooLarge, "request_too_large_error")
}

func TestHandlerUpstreamOverload(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(started)
		<-release
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(upstream.Close)

	u, err := url.Parse(upstream.URL)
	if err != nil {
		t.Fatal(err)
	}
	al := &Allowlist{
		Endpoints: []EndpointRule{{
			EndpointID: "ept", PathPrefix: "/", RequireAuth: true,
			Keys: []KeyRule{{KeyID: "k", Token: "lvx_testtoken", RateLimitPerMin: 1000}},
		}},
	}
	h := NewHandler(HandlerOptions{
		Upstream:      u,
		Allowlist:     al,
		Limiter:       NewRateLimiter(),
		UpstreamSlots: NewUpstreamSlots(1),
	})

	done := make(chan struct{})
	go func() {
		req := httptest.NewRequest(http.MethodGet, "/v1", nil)
		req.Header.Set("Authorization", "Bearer lvx_testtoken")
		h.ServeHTTP(httptest.NewRecorder(), req)
		close(done)
	}()

	<-started
	req2 := httptest.NewRequest(http.MethodGet, "/v1", nil)
	req2.Header.Set("Authorization", "Bearer lvx_testtoken")
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req2)
	if rr.Code != http.StatusServiceUnavailable {
		t.Fatalf("status=%d body=%s", rr.Code, rr.Body.String())
	}
	if got := rr.Header().Get("Retry-After"); got != overloadedRetryAfterSec {
		t.Fatalf("Retry-After=%q", got)
	}
	var errBody errorBody
	if err := json.Unmarshal(rr.Body.Bytes(), &errBody); err != nil {
		t.Fatal(err)
	}
	if errBody.Error.Type != "overloaded_error" {
		t.Fatalf("type=%q", errBody.Error.Type)
	}

	close(release)
	<-done
}
