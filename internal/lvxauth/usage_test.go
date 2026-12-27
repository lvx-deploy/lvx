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
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"lvx-deploy/internal/defaults"
)

const testToken = "lvx_testtoken_SECRETVALUE"

// syncBuffer is a goroutine-safe bytes.Buffer for the usage writer goroutine.
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func (b *syncBuffer) lines() []string {
	var out []string
	sc := bufio.NewScanner(strings.NewReader(b.String()))
	for sc.Scan() {
		if strings.TrimSpace(sc.Text()) != "" {
			out = append(out, sc.Text())
		}
	}
	return out
}

type failingWriter struct{}

func (failingWriter) Write([]byte) (int, error) { return 0, errors.New("disk full") }

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

type timeoutError struct{}

func (timeoutError) Error() string   { return "i/o timeout" }
func (timeoutError) Timeout() bool   { return true }
func (timeoutError) Temporary() bool { return true }

var _ net.Error = timeoutError{}

func usageAllowlist(enabled bool) *Allowlist {
	return &Allowlist{
		ServiceID:    "srv-usage",
		UsageLogging: enabled,
		Endpoints: []EndpointRule{{
			EndpointID: "ept-1", PathPrefix: "/", RequireAuth: true,
			Keys: []KeyRule{{KeyID: "key-1", Token: testToken, RateLimitPerMin: 100}},
		}},
	}
}

type usageHarness struct {
	handler http.Handler
	out     *syncBuffer
	log     *UsageLog
}

func newUsageHarness(t *testing.T, upstream string, al *Allowlist, transport http.RoundTripper, out io.Writer) *usageHarness {
	t.Helper()
	buf := &syncBuffer{}
	if out == nil {
		out = buf
	}
	ul := newUsageLog(out, io.Discard, 64, time.Hour)
	t.Cleanup(ul.Close)
	u, err := url.Parse(upstream)
	if err != nil {
		t.Fatal(err)
	}
	return &usageHarness{
		out: buf,
		log: ul,
		handler: NewHandler(HandlerOptions{
			Upstream:   u,
			Allowlist:  al,
			HealthPath: "/health",
			Limiter:    NewRateLimiter(),
			Usage:      ul,
			transport:  transport,
		}),
	}
}

// events drains the usage log and decodes every emitted line.
func (h *usageHarness) events(t *testing.T) []map[string]any {
	t.Helper()
	h.log.Close()
	var out []map[string]any
	for _, line := range h.out.lines() {
		var ev map[string]any
		if err := json.Unmarshal([]byte(line), &ev); err != nil {
			t.Fatalf("usage line is not JSON: %v\n%s", err, line)
		}
		out = append(out, ev)
	}
	return out
}

func (h *usageHarness) one(t *testing.T) map[string]any {
	t.Helper()
	evs := h.events(t)
	if len(evs) != 1 {
		t.Fatalf("want exactly 1 usage event, got %d: %v", len(evs), evs)
	}
	return evs[0]
}

func okUpstream(t *testing.T, status int, body string) *httptest.Server {
	t.Helper()
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(s.Close)
	return s
}

func authedRequest(method, target string) *http.Request {
	req := httptest.NewRequest(method, target, strings.NewReader(`{"prompt":"hello"}`))
	req.Header.Set("Authorization", "Bearer "+testToken)
	return req
}

func keysOf(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func assertEvent(t *testing.T, ev map[string]any, want map[string]any) {
	t.Helper()
	for k, v := range want {
		got, ok := ev[k]
		if !ok {
			t.Errorf("event missing %q: %v", k, ev)
			continue
		}
		if got != v {
			t.Errorf("event[%q] = %v, want %v (event %v)", k, got, v, ev)
		}
	}
}

func TestUsageEvent_SuccessSchema(t *testing.T) {
	up := okUpstream(t, http.StatusOK, `{"ok":true}`)
	h := newUsageHarness(t, up.URL, usageAllowlist(true), nil, nil)

	rr := httptest.NewRecorder()
	h.handler.ServeHTTP(rr, authedRequest(http.MethodPost, "/v1/chat/completions"))
	if rr.Code != http.StatusOK || rr.Body.String() != `{"ok":true}` {
		t.Fatalf("proxy response changed: %d %q", rr.Code, rr.Body.String())
	}

	ev := h.one(t)
	if rr.Header().Get("X-Request-ID") != ev["request_id"] || !strings.HasPrefix(rr.Header().Get("X-Request-ID"), "req-") {
		t.Fatalf("request ID does not match response header")
	}
	if ev["response_bytes"] != float64(len(rr.Body.Bytes())) {
		t.Fatalf("response byte count differs from returned body")
	}
	assertEvent(t, ev, map[string]any{
		"event": "inference_request", "service_id": "srv-usage", "endpoint_id": "ept-1",
		"key_id": "key-1", "method": "POST", "route": "/v1/chat/completions",
		"status": float64(200), "stream": false,
	})
	wantKeys := []string{"duration_ms", "endpoint_id", "event", "key_id", "method", "request_bytes", "request_id", "response_bytes", "route",
		"service_id", "status", "stream", "timestamp", "ttfb_ms"}
	if got := keysOf(ev); strings.Join(got, ",") != strings.Join(wantKeys, ",") {
		t.Fatalf("event keys = %v, want %v", got, wantKeys)
	}
	if _, err := time.Parse(usageTimestampLayout, ev["timestamp"].(string)); err != nil {
		t.Fatalf("timestamp %q: %v", ev["timestamp"], err)
	}
	if ev["duration_ms"].(float64) < 0 || ev["ttfb_ms"].(float64) < 0 {
		t.Fatalf("negative timings: %v", ev)
	}
	if _, has := ev["error"]; has {
		t.Fatalf("successful request must not carry error: %v", ev)
	}
}

func TestUsageEvent_EndpointPrefixStrippedFromRoute(t *testing.T) {
	up := okUpstream(t, http.StatusOK, `{}`)
	al := usageAllowlist(true)
	al.Endpoints[0].PathPrefix = "/huzzah"
	h := newUsageHarness(t, up.URL, al, nil, nil)

	rr := httptest.NewRecorder()
	h.handler.ServeHTTP(rr, authedRequest(http.MethodPost, "/huzzah/v1/chat/completions"))
	assertEvent(t, h.one(t), map[string]any{"route": "/v1/chat/completions", "endpoint_id": "ept-1"})
}

func TestUsageEvent_PublicEndpointHasNoKey(t *testing.T) {
	up := okUpstream(t, http.StatusOK, `{}`)
	al := usageAllowlist(true)
	al.Endpoints[0].RequireAuth = false
	h := newUsageHarness(t, up.URL, al, nil, nil)

	rr := httptest.NewRecorder()
	h.handler.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/v1/models", nil))
	ev := h.one(t)
	assertEvent(t, ev, map[string]any{"route": "/v1/models", "method": "GET", "status": float64(200)})
	if _, has := ev["key_id"]; has {
		t.Fatalf("public request must not have key_id: %v", ev)
	}
}

func TestUsageEvent_AuthFailures(t *testing.T) {
	up := okUpstream(t, http.StatusOK, `{}`)

	tests := []struct {
		name    string
		mutate  func(*Allowlist)
		req     func() *http.Request
		status  float64
		errKind string
		keyID   string
		hasEpt  bool
	}{
		{
			name:    "missing bearer",
			req:     func() *http.Request { return httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil) },
			status:  401,
			errKind: "unauthorized",
			hasEpt:  true,
		},
		{
			name: "wrong token",
			req: func() *http.Request {
				r := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
				r.Header.Set("Authorization", "Bearer lvx_wrong")
				return r
			},
			status:  401,
			errKind: "unauthorized",
			hasEpt:  true,
		},
		{
			name:    "no active keys",
			mutate:  func(al *Allowlist) { al.Endpoints[0].Keys = nil },
			req:     func() *http.Request { return authedRequest(http.MethodPost, "/v1/chat/completions") },
			status:  401,
			errKind: "unauthorized",
			hasEpt:  true,
		},
		{
			name:    "no matching endpoint",
			mutate:  func(al *Allowlist) { al.Endpoints[0].PathPrefix = "/only" },
			req:     func() *http.Request { return authedRequest(http.MethodPost, "/v1/chat/completions") },
			status:  401,
			errKind: "no_route",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			al := usageAllowlist(true)
			if tc.mutate != nil {
				tc.mutate(al)
			}
			h := newUsageHarness(t, up.URL, al, nil, nil)
			rr := httptest.NewRecorder()
			h.handler.ServeHTTP(rr, tc.req())
			if rr.Code != int(tc.status) {
				t.Fatalf("status = %d", rr.Code)
			}
			ev := h.one(t)
			assertEvent(t, ev, map[string]any{"status": tc.status, "error": tc.errKind, "route": "/v1/chat/completions"})
			if _, has := ev["key_id"]; has {
				t.Fatalf("failed auth must not attribute a key: %v", ev)
			}
			if _, has := ev["endpoint_id"]; has != tc.hasEpt {
				t.Fatalf("endpoint_id present = %v, want %v: %v", has, tc.hasEpt, ev)
			}
		})
	}
}

func TestUsageEvent_RateLimitedKeepsKeyID(t *testing.T) {
	up := okUpstream(t, http.StatusOK, `{}`)
	al := usageAllowlist(true)
	al.Endpoints[0].Keys[0].RateLimitPerMin = 1
	h := newUsageHarness(t, up.URL, al, nil, nil)

	h.handler.ServeHTTP(httptest.NewRecorder(), authedRequest(http.MethodPost, "/v1/completions"))
	rr := httptest.NewRecorder()
	h.handler.ServeHTTP(rr, authedRequest(http.MethodPost, "/v1/completions"))
	if rr.Code != http.StatusTooManyRequests {
		t.Fatalf("status = %d", rr.Code)
	}

	evs := h.events(t)
	if len(evs) != 2 {
		t.Fatalf("want 2 events (one per request), got %d", len(evs))
	}
	assertEvent(t, evs[0], map[string]any{"status": float64(200), "key_id": "key-1"})
	assertEvent(t, evs[1], map[string]any{"status": float64(429), "error": "rate_limited", "key_id": "key-1"})
}

func TestUsageEvent_UpstreamResponses(t *testing.T) {
	tests := []struct {
		status  int
		errKind string
	}{
		{http.StatusBadRequest, ""},
		{http.StatusNotFound, ""},
		{http.StatusInternalServerError, "upstream_error"},
		{http.StatusServiceUnavailable, "upstream_error"},
	}
	for _, tc := range tests {
		up := okUpstream(t, tc.status, `{}`)
		h := newUsageHarness(t, up.URL, usageAllowlist(true), nil, nil)
		rr := httptest.NewRecorder()
		h.handler.ServeHTTP(rr, authedRequest(http.MethodPost, "/v1/chat/completions"))
		if rr.Code != tc.status {
			t.Fatalf("status changed: %d != %d", rr.Code, tc.status)
		}
		ev := h.one(t)
		assertEvent(t, ev, map[string]any{"status": float64(tc.status)})
		if got, _ := ev["error"].(string); got != tc.errKind {
			t.Fatalf("status %d: error = %q, want %q", tc.status, got, tc.errKind)
		}
	}
}

func TestUsageEvent_UpstreamTransportFailures(t *testing.T) {
	tests := []struct {
		name    string
		err     error
		errKind string
	}{
		{"connection refused", errors.New("dial tcp 127.0.0.1:8000: connection refused"), "upstream_error"},
		{"timeout", timeoutError{}, "upstream_timeout"},
		{"deadline exceeded", context.DeadlineExceeded, "upstream_timeout"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			rt := roundTripFunc(func(*http.Request) (*http.Response, error) { return nil, tc.err })
			h := newUsageHarness(t, "http://127.0.0.1:1", usageAllowlist(true), rt, nil)
			rr := httptest.NewRecorder()
			h.handler.ServeHTTP(rr, authedRequest(http.MethodPost, "/v1/chat/completions"))
			if rr.Code != http.StatusBadGateway {
				t.Fatalf("client status = %d, want unchanged 502", rr.Code)
			}
			ev := h.one(t)
			assertEvent(t, ev, map[string]any{"status": float64(502), "error": tc.errKind, "key_id": "key-1"})
		})
	}
}

func TestUsageEvent_ClientDisconnectBeforeResponse(t *testing.T) {
	started := make(chan struct{})
	rt := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		close(started)
		<-r.Context().Done()
		return nil, r.Context().Err()
	})
	h := newUsageHarness(t, "http://127.0.0.1:1", usageAllowlist(true), rt, nil)

	ctx, cancel := context.WithCancel(context.Background())
	req := authedRequest(http.MethodPost, "/v1/chat/completions").WithContext(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		h.handler.ServeHTTP(httptest.NewRecorder(), req)
	}()
	<-started
	cancel()
	<-done

	ev := h.one(t)
	assertEvent(t, ev, map[string]any{"status": float64(499), "error": "client_disconnected", "key_id": "key-1"})
}

func TestUsageEvent_StreamingPassesThroughAndRecordsStream(t *testing.T) {
	release := make(chan struct{})
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		_, _ = io.WriteString(w, "data: one\n\n")
		w.(http.Flusher).Flush()
		<-release
		_, _ = io.WriteString(w, "data: two\n\ndata: [DONE]\n\n")
	}))
	t.Cleanup(up.Close)
	h := newUsageHarness(t, up.URL, usageAllowlist(true), nil, nil)
	front := httptest.NewServer(h.handler)
	t.Cleanup(front.Close)

	req, _ := http.NewRequest(http.MethodPost, front.URL+"/v1/chat/completions", strings.NewReader(`{"stream":true}`))
	req.Header.Set("Authorization", "Bearer "+testToken)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()

	// The first chunk must arrive while the upstream is still blocked: the
	// wrapper must not buffer or break incremental flushing.
	br := bufio.NewReader(resp.Body)
	first := make(chan string, 1)
	go func() {
		line, _ := br.ReadString('\n')
		first <- line
	}()
	select {
	case line := <-first:
		if line != "data: one\n" {
			t.Fatalf("first chunk = %q", line)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("first SSE chunk was buffered by the usage wrapper")
	}
	close(release)
	rest, _ := io.ReadAll(br)
	if !strings.Contains(string(rest), "data: [DONE]") {
		t.Fatalf("stream tail = %q", rest)
	}

	waitForLines(t, h.out, 1)
	ev := h.one(t)
	assertEvent(t, ev, map[string]any{"stream": true, "status": float64(200), "route": "/v1/chat/completions"})
	if _, has := ev["ttfb_ms"]; !has {
		t.Fatalf("streaming event missing ttfb_ms: %v", ev)
	}
}

func TestUsageEvent_ClientDisconnectMidStream(t *testing.T) {
	release := make(chan struct{})
	t.Cleanup(func() { close(release) })
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		_, _ = io.WriteString(w, "data: one\n\n")
		w.(http.Flusher).Flush()
		select {
		case <-release:
		case <-r.Context().Done():
		}
	}))
	t.Cleanup(up.Close)
	h := newUsageHarness(t, up.URL, usageAllowlist(true), nil, nil)
	front := httptest.NewServer(h.handler)
	t.Cleanup(front.Close)

	ctx, cancel := context.WithCancel(context.Background())
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, front.URL+"/v1/chat/completions", strings.NewReader(`{}`))
	req.Header.Set("Authorization", "Bearer "+testToken)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	br := bufio.NewReader(resp.Body)
	if _, err := br.ReadString('\n'); err != nil {
		t.Fatal(err)
	}
	cancel()
	resp.Body.Close()

	waitForLines(t, h.out, 1)
	ev := h.one(t)
	assertEvent(t, ev, map[string]any{"error": "client_disconnected", "stream": true, "status": float64(200)})
}

func TestUsageEvent_ExcludesHealthAndBootstrap(t *testing.T) {
	up := okUpstream(t, http.StatusOK, `{}`)
	al := usageAllowlist(true)
	al.Endpoints[0].RequireAuth = false
	h := newUsageHarness(t, up.URL, al, nil, nil)

	h.handler.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/health", nil))
	h.handler.ServeHTTP(httptest.NewRecorder(),
		httptest.NewRequest(http.MethodGet, defaults.ServiceBootstrapHTTPPath("srv-usage"), nil))
	if evs := h.events(t); len(evs) != 0 {
		t.Fatalf("health/bootstrap must not emit usage events: %v", evs)
	}
}

func TestUsageEvent_DisabledEmitsNothingButProxiesAndKeepsOperationalLogs(t *testing.T) {
	var logs bytes.Buffer
	prev := log.Writer()
	log.SetOutput(&logs)
	t.Cleanup(func() { log.SetOutput(prev) })

	up := okUpstream(t, http.StatusOK, `{"ok":true}`)
	h := newUsageHarness(t, up.URL, usageAllowlist(false), nil, nil)
	rr := httptest.NewRecorder()
	h.handler.ServeHTTP(rr, authedRequest(http.MethodPost, "/v1/chat/completions"))
	if rr.Code != http.StatusOK || rr.Body.String() != `{"ok":true}` {
		t.Fatalf("disabled usage logging changed proxying: %d %q", rr.Code, rr.Body.String())
	}
	h.handler.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil))

	failing := roundTripFunc(func(*http.Request) (*http.Response, error) { return nil, errors.New("boom") })
	h2 := newUsageHarness(t, "http://127.0.0.1:1", usageAllowlist(false), failing, nil)
	rr = httptest.NewRecorder()
	h2.handler.ServeHTTP(rr, authedRequest(http.MethodPost, "/v1/chat/completions"))
	if rr.Code != http.StatusBadGateway {
		t.Fatalf("status = %d", rr.Code)
	}

	for _, hh := range []*usageHarness{h, h2} {
		if evs := hh.events(t); len(evs) != 0 {
			t.Fatalf("disabled usage logging emitted events: %v", evs)
		}
	}
	if !strings.Contains(logs.String(), "http: proxy error: boom") {
		t.Fatalf("operational proxy error log missing when usage logging disabled: %q", logs.String())
	}
}

func TestUsageEvent_NilUsageLogIsNoOp(t *testing.T) {
	up := okUpstream(t, http.StatusOK, `{}`)
	u, _ := url.Parse(up.URL)
	h := NewHandler(HandlerOptions{Upstream: u, Allowlist: usageAllowlist(true), HealthPath: "/health"})
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, authedRequest(http.MethodPost, "/v1/chat/completions"))
	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d", rr.Code)
	}
}

func TestUsageEvent_LogsOperationalErrorWhenEnabled(t *testing.T) {
	var logs bytes.Buffer
	prev := log.Writer()
	log.SetOutput(&logs)
	t.Cleanup(func() { log.SetOutput(prev) })

	failing := roundTripFunc(func(*http.Request) (*http.Response, error) { return nil, errors.New("boom") })
	h := newUsageHarness(t, "http://127.0.0.1:1", usageAllowlist(true), failing, nil)
	h.handler.ServeHTTP(httptest.NewRecorder(), authedRequest(http.MethodPost, "/v1/chat/completions"))
	if !strings.Contains(logs.String(), "http: proxy error: boom") {
		t.Fatalf("operational log missing: %q", logs.String())
	}
	for _, line := range h.out.lines() {
		if strings.Contains(line, "boom") {
			t.Fatalf("operational error text leaked into usage event: %s", line)
		}
	}
}

func TestUsageEvent_ExcludesSensitiveData(t *testing.T) {
	up := okUpstream(t, http.StatusOK, `{"choices":[{"message":{"content":"SECRET_COMPLETION"}}]}`)
	h := newUsageHarness(t, up.URL, usageAllowlist(true), nil, nil)

	req := httptest.NewRequest("BREW", "/v1/chat/completions/with/SECRET_PATH_SEGMENT?api_key=SECRET_QUERY&q=SECRET_PROMPT",
		strings.NewReader(`{"messages":[{"content":"SECRET_PROMPT"}]}`))
	req.Host = "secret-host.example.com"
	req.RemoteAddr = "203.0.113.77:54321"
	req.Header.Set("Authorization", "Bearer "+testToken)
	req.Header.Set("X-Forwarded-For", "198.51.100.9")
	req.Header.Set("User-Agent", "SECRET_UA")
	h.handler.ServeHTTP(httptest.NewRecorder(), req)

	h.log.Close()
	raw := strings.Join(h.out.lines(), "\n")
	for _, secret := range []string{
		testToken, "SECRETVALUE", "Bearer", "SECRET_QUERY", "SECRET_PROMPT", "SECRET_COMPLETION",
		"SECRET_PATH_SEGMENT", "SECRET_UA", "secret-host", "203.0.113.77", "198.51.100.9", "api_key", "BREW",
	} {
		if strings.Contains(raw, secret) {
			t.Fatalf("usage event leaked %q:\n%s", secret, raw)
		}
	}
	var ev map[string]any
	if err := json.Unmarshal([]byte(raw), &ev); err != nil {
		t.Fatal(err)
	}
	assertEvent(t, ev, map[string]any{"route": "other", "method": "OTHER", "key_id": "key-1"})
}

func TestUsageEvent_LogWriteFailureDoesNotAffectRequest(t *testing.T) {
	up := okUpstream(t, http.StatusOK, `{"ok":true}`)
	h := newUsageHarness(t, up.URL, usageAllowlist(true), nil, failingWriter{})

	rr := httptest.NewRecorder()
	h.handler.ServeHTTP(rr, authedRequest(http.MethodPost, "/v1/chat/completions"))
	if rr.Code != http.StatusOK || rr.Body.String() != `{"ok":true}` {
		t.Fatalf("log failure changed response: %d %q", rr.Code, rr.Body.String())
	}
	h.log.Close()
	if h.log.failed.Load() != 1 {
		t.Fatalf("failed writes = %d, want 1", h.log.failed.Load())
	}
}

func TestUsageLog_DropsInsteadOfBlockingWhenFull(t *testing.T) {
	gate := make(chan struct{})
	blocked := &blockingWriter{gate: gate}
	var errOut syncBuffer
	l := newUsageLog(blocked, &errOut, 1, time.Hour)

	finished := make(chan struct{})
	go func() {
		defer close(finished)
		for i := 0; i < 50; i++ {
			l.Emit(UsageEvent{Event: usageEventName, Method: "POST", Route: "/v1/models", Status: 200})
		}
	}()
	select {
	case <-finished:
	case <-time.After(3 * time.Second):
		t.Fatal("Emit blocked on a stalled writer")
	}
	if l.dropped.Load() == 0 {
		t.Fatal("expected drops with a full queue")
	}
	close(gate)
	l.Close()
	if !strings.Contains(errOut.String(), "dropped") {
		t.Fatalf("drop notice missing from operational stream: %q", errOut.String())
	}
}

func TestUsageLog_EmitAfterCloseIsSafeAndCloseIdempotent(t *testing.T) {
	var out syncBuffer
	l := newUsageLog(&out, io.Discard, 4, time.Hour)
	l.Emit(UsageEvent{Event: usageEventName, Method: "GET", Route: "/v1/models", Status: 200})
	l.Close()
	l.Close()
	l.Emit(UsageEvent{Event: usageEventName})
	if got := len(out.lines()); got != 1 {
		t.Fatalf("lines = %d, want 1 (drained before close, none after)", got)
	}
	var nilLog *UsageLog
	nilLog.Emit(UsageEvent{})
	nilLog.Close()
}

type blockingWriter struct {
	gate chan struct{}
}

func (b *blockingWriter) Write(p []byte) (int, error) {
	<-b.gate
	return len(p), nil
}

func TestNormalizeRoute(t *testing.T) {
	tests := map[string]string{
		"/v1/chat/completions":     "/v1/chat/completions",
		"/v1/chat/completions/":    "/v1/chat/completions",
		"/v1/embeddings":           "/v1/embeddings",
		"/v1/models":               "/v1/models",
		"/v1/audio/transcriptions": "/v1/audio/transcriptions",
		"/v1/models/some-model":    "other",
		"/v1/chat/completions/x":   "other",
		"/":                        "other",
		"":                         "other",
		"/admin?token=abc":         "other",
		"/secret/abc":              "other",
	}
	for in, want := range tests {
		if got := normalizeRoute(in); got != want {
			t.Errorf("normalizeRoute(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestNormalizeMethod(t *testing.T) {
	for _, m := range []string{"GET", "POST", "PUT", "PATCH", "DELETE", "HEAD", "OPTIONS"} {
		if got := normalizeMethod(m); got != m {
			t.Errorf("normalizeMethod(%q) = %q", m, got)
		}
	}
	for _, m := range []string{"", "get", "BREW", "PROPFIND", "SECRET"} {
		if got := normalizeMethod(m); got != "OTHER" {
			t.Errorf("normalizeMethod(%q) = %q, want OTHER", m, got)
		}
	}
}

func TestLoadAllowlistFile_UsageLogging(t *testing.T) {
	cases := map[string]bool{
		`{"service_id":"srv-1","usage_logging":true,"endpoints":[]}`:  true,
		`{"service_id":"srv-1","usage_logging":false,"endpoints":[]}`: false,
		`{"service_id":"srv-1","endpoints":[]}`:                       false,
	}
	for body, want := range cases {
		al, err := LoadAllowlistFile(writeTempConfig(t, body))
		if err != nil {
			t.Fatal(err)
		}
		if al.UsageLogging != want {
			t.Errorf("%s: UsageLogging = %v, want %v", body, al.UsageLogging, want)
		}
	}
}

func TestLoadAllowlistCloud_UsageLogging(t *testing.T) {
	cases := map[string]bool{
		`{"service_id":"srv-1","revision":1,"usage_logging":true,"endpoints":[]}`:  true,
		`{"service_id":"srv-1","revision":1,"usage_logging":false,"endpoints":[]}`: false,
		`{"service_id":"srv-1","revision":1,"endpoints":[]}`:                       false,
	}
	for body, want := range cases {
		al, err := LoadAllowlistCloud(context.Background(),
			CloudLoadConfig{Bucket: "b", ServiceID: "srv-1"}, &fakeS3{body: body}, &fakeSecrets{})
		if err != nil {
			t.Fatal(err)
		}
		if al.UsageLogging != want {
			t.Errorf("%s: UsageLogging = %v, want %v", body, al.UsageLogging, want)
		}
	}
}

func waitForLines(t *testing.T, buf *syncBuffer, n int) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if len(buf.lines()) >= n {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %d usage line(s); have %d", n, len(buf.lines()))
}
