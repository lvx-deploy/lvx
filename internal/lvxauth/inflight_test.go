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
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

func inFlightTestHandler(upstream string, gauge *InFlight, slots *UpstreamSlots) http.Handler {
	u, _ := url.Parse(upstream)
	return NewHandler(HandlerOptions{
		Upstream: u,
		Allowlist: &Allowlist{Endpoints: []EndpointRule{{
			EndpointID: "ept", PathPrefix: "/", RequireAuth: true,
			Keys: []KeyRule{{KeyID: "key", Token: "lvx_testtoken", RateLimitPerMin: 1000}},
		}}},
		InFlight: gauge, UpstreamSlots: slots,
	})
}

func TestInFlightCountsOnlyAdmittedChatRequests(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(started)
		<-release
		w.WriteHeader(http.StatusOK)
	}))
	defer upstream.Close()
	gauge := &InFlight{}
	h := inFlightTestHandler(upstream.URL, gauge, NewUpstreamSlots(1))
	done := make(chan struct{})
	go func() {
		r := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader("{}"))
		r.Header.Set("Authorization", "Bearer lvx_testtoken")
		h.ServeHTTP(httptest.NewRecorder(), r)
		close(done)
	}()
	<-started
	if got := gauge.Value(); got != 1 {
		t.Fatalf("in flight = %d, want 1", got)
	}
	for _, tc := range []struct {
		token string
		want  int
	}{{"", http.StatusUnauthorized}, {"lvx_testtoken", http.StatusServiceUnavailable}} {
		r := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader("{}"))
		if tc.token != "" {
			r.Header.Set("Authorization", "Bearer "+tc.token)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != tc.want || gauge.Value() != 1 {
			t.Fatalf("rejected request status=%d in flight=%d", w.Code, gauge.Value())
		}
	}
	metrics := httptest.NewRecorder()
	inFlightMetricsHandler(gauge).ServeHTTP(metrics, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	if strings.TrimSpace(metrics.Body.String()) != `{"chat_requests_in_flight":1}` {
		t.Fatalf("metrics = %s", metrics.Body.String())
	}
	close(release)
	<-done
	if got := gauge.Value(); got != 0 {
		t.Fatalf("in flight after completion = %d", got)
	}
}

func TestInFlightExcludesOtherRoutesAndReleasesOnFailure(t *testing.T) {
	gauge := &InFlight{}
	h := inFlightTestHandler("http://127.0.0.1:1", gauge, nil)
	for _, path := range []string{"/v1/models", "/v1/chat/completions"} {
		r := httptest.NewRequest(http.MethodPost, path, nil)
		r.Header.Set("Authorization", "Bearer lvx_testtoken")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != http.StatusBadGateway || gauge.Value() != 0 {
			t.Fatalf("%s status=%d in flight=%d", path, w.Code, gauge.Value())
		}
	}
}

func TestInFlightExcludesActiveModelRequests(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(started)
		<-release
		w.WriteHeader(http.StatusOK)
	}))
	defer upstream.Close()
	gauge := &InFlight{}
	h := inFlightTestHandler(upstream.URL, gauge, nil)
	done := make(chan struct{})
	go func() {
		r := httptest.NewRequest(http.MethodGet, "/v1/models", nil)
		r.Header.Set("Authorization", "Bearer lvx_testtoken")
		h.ServeHTTP(httptest.NewRecorder(), r)
		close(done)
	}()
	<-started
	if got := gauge.Value(); got != 0 {
		t.Fatalf("model request counted as chat: %d", got)
	}
	close(release)
	<-done
}

func TestInFlightCountsRewrittenChatPath(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" {
			t.Errorf("upstream path = %q", r.URL.Path)
		}
		close(started)
		<-release
	}))
	defer upstream.Close()
	u, _ := url.Parse(upstream.URL)
	gauge := &InFlight{}
	h := NewHandler(HandlerOptions{
		Upstream: u,
		Allowlist: &Allowlist{Endpoints: []EndpointRule{{
			EndpointID: "ept", PathPrefix: "/api", RequireAuth: true,
			Keys: []KeyRule{{KeyID: "key", Token: "lvx_testtoken", RateLimitPerMin: 1000}},
		}}},
		InFlight: gauge,
	})
	done := make(chan struct{})
	go func() {
		r := httptest.NewRequest(http.MethodPost, "/api/v1/chat/completions", strings.NewReader("{}"))
		r.Header.Set("Authorization", "Bearer lvx_testtoken")
		h.ServeHTTP(httptest.NewRecorder(), r)
		close(done)
	}()
	<-started
	if got := gauge.Value(); got != 1 {
		t.Fatalf("rewritten chat request count = %d", got)
	}
	close(release)
	<-done
}

func TestInFlightCountsConcurrentChatRequests(t *testing.T) {
	const requests = 10
	started := make(chan struct{}, requests)
	release := make(chan struct{})
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		started <- struct{}{}
		<-release
	}))
	defer upstream.Close()
	gauge := &InFlight{}
	h := inFlightTestHandler(upstream.URL, gauge, NewUpstreamSlots(requests))
	done := make(chan struct{}, requests)
	for i := 0; i < requests; i++ {
		go func() {
			r := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader("{}"))
			r.Header.Set("Authorization", "Bearer lvx_testtoken")
			h.ServeHTTP(httptest.NewRecorder(), r)
			done <- struct{}{}
		}()
	}
	for i := 0; i < requests; i++ {
		<-started
	}
	if got := gauge.Value(); got != requests {
		t.Errorf("in flight = %d, want %d", got, requests)
	}
	close(release)
	for i := 0; i < requests; i++ {
		<-done
	}
	if got := gauge.Value(); got != 0 {
		t.Fatalf("in flight after completion = %d", got)
	}
}

func TestInFlightMetricsRoute(t *testing.T) {
	gauge := &InFlight{}
	h := inFlightMetricsHandler(gauge)
	for _, tc := range []struct {
		method, path string
		want         int
	}{{http.MethodGet, "/metrics", http.StatusOK}, {http.MethodPost, "/metrics", http.StatusNotFound}, {http.MethodGet, "/other", http.StatusNotFound}} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(tc.method, tc.path, nil))
		if w.Code != tc.want {
			t.Fatalf("%s %s: got %d, want %d", tc.method, tc.path, w.Code, tc.want)
		}
	}
	if !strings.HasPrefix(inFlightMetricsAddress, "127.0.0.1:") {
		t.Fatalf("metrics listener is not loopback: %q", inFlightMetricsAddress)
	}
	w := httptest.NewRecorder()
	inFlightMetricsHandler(nil).ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("missing counter status=%d, want unavailable", w.Code)
	}
}

func TestLocalAuthRevisionReportsLoadedPolicy(t *testing.T) {
	store := NewAllowlistStore(nil)
	h := localStatusHandler(&InFlight{}, store)
	get := func(method string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(method, "/auth-revision", nil))
		return w
	}
	if got := get(http.MethodGet).Code; got != http.StatusServiceUnavailable {
		t.Fatalf("empty policy status = %d", got)
	}
	store.Store(&Allowlist{Revision: 42, Endpoints: []EndpointRule{{Keys: []KeyRule{{Token: "secret-token"}}}}})
	w := get(http.MethodGet)
	if w.Code != http.StatusOK || strings.TrimSpace(w.Body.String()) != `{"revision":42}` {
		t.Fatalf("unexpected revision response: %d %s", w.Code, w.Body.String())
	}
	store.Store(&Allowlist{Revision: 43})
	if got := strings.TrimSpace(get(http.MethodGet).Body.String()); got != `{"revision":43}` {
		t.Fatalf("revision was not updated: %s", got)
	}
	if got := get(http.MethodPost).Code; got != http.StatusNotFound {
		t.Fatalf("POST status = %d", got)
	}
}

func TestInFlightStreamingDisconnect(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, "data: started\n\n")
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	}))
	defer upstream.Close()
	gauge := &InFlight{}
	front := httptest.NewServer(inFlightTestHandler(upstream.URL, gauge, nil))
	defer front.Close()
	req, _ := http.NewRequest(http.MethodPost, front.URL+"/v1/chat/completions", strings.NewReader("{}"))
	req.Header.Set("Authorization", "Bearer lvx_testtoken")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	if got := gauge.Value(); got != 1 {
		t.Fatalf("in flight during stream = %d", got)
	}
	_ = resp.Body.Close()
	deadline := time.Now().Add(3 * time.Second)
	for gauge.Value() != 0 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if got := gauge.Value(); got != 0 {
		t.Fatalf("in flight after disconnect = %d", got)
	}
}
