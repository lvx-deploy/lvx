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

package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"lvx-deploy/internal/lvxauth"
)

func TestStreamingCountEndsOnDisconnect(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, "data: started\n\n")
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	}))
	defer upstream.Close()
	u, _ := url.Parse(upstream.URL)
	c := &counter{}
	proxy := httptest.NewServer(c.proxy(u))
	defer proxy.Close()
	resp, err := http.Post(proxy.URL+"/v1/chat/completions", "application/json", strings.NewReader("{}"))
	if err != nil {
		t.Fatal(err)
	}
	if got := c.active.Load(); got != 1 {
		t.Fatalf("active during stream = %d, want 1", got)
	}
	_ = resp.Body.Close()
	deadline := time.Now().Add(3 * time.Second)
	for c.active.Load() != 0 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if got := c.active.Load(); got != 0 {
		t.Fatalf("active after disconnect = %d, want 0", got)
	}
}

func TestOnlyChatIsCountedAndFailuresRelease(t *testing.T) {
	c := &counter{}
	u, _ := url.Parse("http://127.0.0.1:1")
	h := c.proxy(u)
	for _, path := range []string{"/v1/chat/completions", "/v1/models"} {
		r := httptest.NewRequest(http.MethodPost, path, nil)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != http.StatusBadGateway || c.active.Load() != 0 {
			t.Fatalf("%s: status=%d active=%d", path, w.Code, c.active.Load())
		}
	}
	w := httptest.NewRecorder()
	c.metrics(w, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	if strings.TrimSpace(w.Body.String()) != `{"chat_requests_in_flight":0}` {
		t.Fatalf("metrics = %s", w.Body.String())
	}
}

func TestNormalCompletionAndOtherRoutes(t *testing.T) {
	started := make(chan string, 2)
	release := make(chan struct{})
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		started <- r.URL.Path
		<-release
		w.WriteHeader(http.StatusOK)
	}))
	defer upstream.Close()
	u, _ := url.Parse(upstream.URL)
	c := &counter{}
	h := c.proxy(u)
	done := make(chan struct{}, 2)
	for _, path := range []string{"/v1/chat/completions", "/v1/models"} {
		go func(path string) {
			h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, path, nil))
			done <- struct{}{}
		}(path)
	}
	<-started
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("requests did not reach upstream")
	}
	if got := c.active.Load(); got != 1 {
		t.Fatalf("active with chat and models = %d, want 1", got)
	}
	close(release)
	<-done
	<-done
	if got := c.active.Load(); got != 0 {
		t.Fatalf("active after completion = %d, want 0", got)
	}
}

func TestSidecarRejectsBeforeProxyCount(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(started)
		<-release
		w.WriteHeader(http.StatusOK)
	}))
	defer upstream.Close()
	u, _ := url.Parse(upstream.URL)
	c := &counter{}
	proxy := httptest.NewServer(c.proxy(u))
	defer proxy.Close()
	p, _ := url.Parse(proxy.URL)
	auth := lvxauth.NewHandler(lvxauth.HandlerOptions{
		Upstream: p,
		Allowlist: &lvxauth.Allowlist{Endpoints: []lvxauth.EndpointRule{{
			EndpointID: "ept", PathPrefix: "/", RequireAuth: true,
			Keys: []lvxauth.KeyRule{{KeyID: "k", Token: "lvx_testtoken", RateLimitPerMin: 1000}},
		}}},
	})
	denied := httptest.NewRecorder()
	auth.ServeHTTP(denied, httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader("{}")))
	if denied.Code != http.StatusUnauthorized || c.active.Load() != 0 {
		t.Fatalf("unauthorized status=%d active=%d", denied.Code, c.active.Load())
	}
	done := make(chan struct{})
	go func() {
		request := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader("{}"))
		request.Header.Set("Authorization", "Bearer lvx_testtoken")
		auth.ServeHTTP(httptest.NewRecorder(), request)
		close(done)
	}()
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("authorized request did not reach upstream")
	}
	if got := c.active.Load(); got != 1 {
		t.Fatalf("authorized request active = %d, want 1", got)
	}
	close(release)
	<-done
	if got := c.active.Load(); got != 0 {
		t.Fatalf("active after completion = %d, want 0", got)
	}
}
