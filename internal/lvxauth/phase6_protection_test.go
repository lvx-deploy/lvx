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
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestRateLimiterFakeClockKeyIsolationAndRecovery(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	limiter := NewRateLimiter()
	limiter.now = func() time.Time { return now }

	for i := 0; i < 2; i++ {
		if !limiter.Allow("key-a", 2) {
			t.Fatalf("key-a request %d should pass", i+1)
		}
	}
	if limiter.Allow("key-a", 2) {
		t.Fatal("key-a should be exhausted")
	}
	if !limiter.Allow("key-b", 2) {
		t.Fatal("key-b must have an independent bucket")
	}

	now = now.Add(30 * time.Second)
	if !limiter.Allow("key-a", 2) {
		t.Fatal("key-a should recover one token after 30 seconds at 2/min")
	}
	if limiter.Allow("key-a", 2) {
		t.Fatal("key-a should have recovered exactly one token")
	}
}

func TestHandlerIPLimitFakeClockIsolationAndRecovery(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("unauthenticated request must not reach upstream")
	}))
	t.Cleanup(upstream.Close)

	now := time.Unix(1_700_000_000, 0)
	limiter := NewRateLimiter()
	limiter.now = func() time.Time { return now }
	handler := NewHandler(HandlerOptions{
		Upstream:                  mustParseURL(t, upstream.URL),
		PreAuthRateLimitPerMin:    1,
		FailedAuthRateLimitPerMin: 100,
		Allowlist: &Allowlist{Endpoints: []EndpointRule{{
			EndpointID: "ept", PathPrefix: "/", RequireAuth: true,
			Keys: []KeyRule{{KeyID: "key", Token: "lvx_valid", RateLimitPerMin: 100}},
		}}},
		Limiter: limiter,
	})

	requestFrom := func(ip string) *http.Request {
		req := httptest.NewRequest(http.MethodGet, "/v1/models", nil)
		req.RemoteAddr = ip + ":12345"
		return req
	}

	assertJSONAuthError(t, handler, requestFrom("198.51.100.10"), http.StatusUnauthorized, errTypeAuthentication)
	assertJSONAuthError(t, handler, requestFrom("198.51.100.10"), http.StatusTooManyRequests, errTypePreAuthRateLimit)
	assertJSONAuthError(t, handler, requestFrom("198.51.100.11"), http.StatusUnauthorized, errTypeAuthentication)

	now = now.Add(time.Minute)
	assertJSONAuthError(t, handler, requestFrom("198.51.100.10"), http.StatusUnauthorized, errTypeAuthentication)
}

func TestAllowlistRateChangeAppliesToExistingBucket(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(upstream.Close)

	now := time.Unix(1_700_000_000, 0)
	limiter := NewRateLimiter()
	limiter.now = func() time.Time { return now }
	store := NewAllowlistStore(phase6Allowlist(false, 1))
	handler := newTestHandlerStore(t, upstream.URL, store, limiter)

	request := func() *http.Request {
		req := httptest.NewRequest(http.MethodGet, "/v1/models", nil)
		req.Header.Set("Authorization", "Bearer "+testToken)
		return req
	}

	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, request())
	if rr.Code != http.StatusOK {
		t.Fatalf("initial request status=%d", rr.Code)
	}
	assertJSONAuthError(t, handler, request(), http.StatusTooManyRequests, errTypeRateLimit)

	updated := phase6Allowlist(false, 60)
	updated.Revision = 2
	store.Store(updated)

	// The reload preserves the exhausted bucket. Time accrued under the old
	// 1/min rate is credited first, then the new 60/min refill rate applies.
	now = now.Add(30 * time.Second)
	assertJSONAuthError(t, handler, request(), http.StatusTooManyRequests, errTypeRateLimit)
	now = now.Add(500 * time.Millisecond)
	rr = httptest.NewRecorder()
	handler.ServeHTTP(rr, request())
	if rr.Code != http.StatusOK {
		t.Fatalf("request after changed-rate refill status=%d body=%s", rr.Code, rr.Body.String())
	}
}

func TestHandlerStreamingRequestSaturatesAndReleasesUpstreamSlot(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	var releaseOnce sync.Once
	releaseStream := func() { releaseOnce.Do(func() { close(release) }) }
	t.Cleanup(releaseStream)
	var upstreamCalls atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if upstreamCalls.Add(1) == 1 {
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = io.WriteString(w, "data: {\"id\":\"first\"}\n\n")
			if flusher, ok := w.(http.Flusher); ok {
				flusher.Flush()
			}
			close(started)
			<-release
			_, _ = io.WriteString(w, "data: [DONE]\n\n")
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(upstream.Close)

	handler := NewHandler(HandlerOptions{
		Upstream:      mustParseURL(t, upstream.URL),
		Allowlist:     phase6Allowlist(false, 100),
		Limiter:       NewRateLimiter(),
		UpstreamSlots: NewUpstreamSlots(1),
	})

	firstDone := make(chan *httptest.ResponseRecorder, 1)
	go func() {
		req := phase6AuthedRequest(http.MethodPost, "/v1/chat/completions", `{"stream":true}`)
		rr := httptest.NewRecorder()
		handler.ServeHTTP(rr, req)
		firstDone <- rr
	}()
	<-started

	second := phase6AuthedRequest(http.MethodPost, "/v1/chat/completions", `{"stream":true}`)
	assertJSONAuthError(t, handler, second, http.StatusServiceUnavailable, errTypeOverloaded)
	if got := upstreamCalls.Load(); got != 1 {
		t.Fatalf("overloaded request reached upstream: calls=%d", got)
	}

	releaseStream()
	first := <-firstDone
	if first.Code != http.StatusOK || !strings.Contains(first.Body.String(), "[DONE]") {
		t.Fatalf("stream response status=%d body=%q", first.Code, first.Body.String())
	}

	third := phase6AuthedRequest(http.MethodPost, "/v1/chat/completions", `{"stream":false}`)
	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, third)
	if rr.Code != http.StatusOK {
		t.Fatalf("request after stream release status=%d body=%s", rr.Code, rr.Body.String())
	}
	if got := upstreamCalls.Load(); got != 2 {
		t.Fatalf("upstream calls=%d, want 2", got)
	}
}

func TestHandlerBodyLimitExactAndChunkedBoundary(t *testing.T) {
	var upstreamCalls atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		upstreamCalls.Add(1)
		if _, err := io.ReadAll(r.Body); err != nil {
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(upstream.Close)

	handler := NewHandler(HandlerOptions{
		Upstream:          mustParseURL(t, upstream.URL),
		Allowlist:         phase6Allowlist(false, 100),
		Limiter:           NewRateLimiter(),
		MaxProxyBodyBytes: 8,
	})

	request := func(body string, chunked bool) *http.Request {
		req := phase6AuthedRequest(http.MethodPost, "/v1/chat/completions", body)
		if chunked {
			req.ContentLength = -1
			req.TransferEncoding = []string{"chunked"}
		}
		return req
	}

	for _, tc := range []struct {
		name    string
		body    string
		chunked bool
		status  int
	}{
		{name: "known length at limit", body: "12345678", status: http.StatusOK},
		{name: "known length above limit", body: "123456789", status: http.StatusRequestEntityTooLarge},
		{name: "chunked at limit", body: "12345678", chunked: true, status: http.StatusOK},
		{name: "chunked above limit", body: "123456789", chunked: true, status: http.StatusRequestEntityTooLarge},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rr := httptest.NewRecorder()
			handler.ServeHTTP(rr, request(tc.body, tc.chunked))
			if rr.Code != tc.status {
				t.Fatalf("status=%d, want %d body=%s", rr.Code, tc.status, rr.Body.String())
			}
		})
	}

	// The known oversized request is rejected before contacting upstream. A
	// chunked request can only be classified once its streamed body crosses the
	// limit, so it may already have opened the upstream request.
	if got := upstreamCalls.Load(); got < 2 || got > 3 {
		t.Fatalf("upstream calls=%d, want 2 or 3", got)
	}
}

func TestRejectedUsageEventsAreSanitized(t *testing.T) {
	t.Run("rate limited", func(t *testing.T) {
		upstream := okUpstream(t, http.StatusOK, `{}`)
		now := time.Unix(1_700_000_000, 0)
		limiter := NewRateLimiter()
		limiter.now = func() time.Time { return now }
		log, out := phase6UsageLog(t)
		handler := NewHandler(HandlerOptions{
			Upstream:  mustParseURL(t, upstream.URL),
			Allowlist: phase6Allowlist(true, 1),
			Limiter:   limiter,
			Usage:     log,
		})

		handler.ServeHTTP(httptest.NewRecorder(), phase6SensitiveRequest())
		rr := httptest.NewRecorder()
		handler.ServeHTTP(rr, phase6SensitiveRequest())
		if rr.Code != http.StatusTooManyRequests {
			t.Fatalf("status=%d body=%s", rr.Code, rr.Body.String())
		}

		event := phase6EventWithStatus(t, phase6UsageEvents(t, log, out), http.StatusTooManyRequests)
		assertEvent(t, event, map[string]any{
			"status": float64(http.StatusTooManyRequests), "error": usageErrRateLimited, "key_id": "key-1",
		})
		assertPhase6UsagePrivacy(t, event)
	})

	t.Run("request too large", func(t *testing.T) {
		upstream := okUpstream(t, http.StatusOK, `{}`)
		log, out := phase6UsageLog(t)
		handler := NewHandler(HandlerOptions{
			Upstream:          mustParseURL(t, upstream.URL),
			Allowlist:         phase6Allowlist(true, 100),
			Limiter:           NewRateLimiter(),
			Usage:             log,
			MaxProxyBodyBytes: 8,
		})

		rr := httptest.NewRecorder()
		req := phase6SensitiveRequest()
		req.ContentLength = -1
		req.TransferEncoding = []string{"chunked"}
		handler.ServeHTTP(rr, req)
		if rr.Code != http.StatusRequestEntityTooLarge {
			t.Fatalf("status=%d body=%s", rr.Code, rr.Body.String())
		}

		event := phase6EventWithStatus(t, phase6UsageEvents(t, log, out), http.StatusRequestEntityTooLarge)
		assertEvent(t, event, map[string]any{
			"status": float64(http.StatusRequestEntityTooLarge), "error": usageErrRequestTooLarge,
		})
		assertPhase6UsagePrivacy(t, event)
	})

	t.Run("overloaded", func(t *testing.T) {
		started := make(chan struct{})
		release := make(chan struct{})
		var releaseOnce sync.Once
		releaseRequest := func() { releaseOnce.Do(func() { close(release) }) }
		t.Cleanup(releaseRequest)
		upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			close(started)
			<-release
			w.WriteHeader(http.StatusOK)
		}))
		t.Cleanup(upstream.Close)

		log, out := phase6UsageLog(t)
		handler := NewHandler(HandlerOptions{
			Upstream:      mustParseURL(t, upstream.URL),
			Allowlist:     phase6Allowlist(true, 100),
			Limiter:       NewRateLimiter(),
			Usage:         log,
			UpstreamSlots: NewUpstreamSlots(1),
		})

		firstDone := make(chan struct{})
		go func() {
			handler.ServeHTTP(httptest.NewRecorder(), phase6AuthedRequest(http.MethodGet, "/v1/models", ""))
			close(firstDone)
		}()
		<-started

		rr := httptest.NewRecorder()
		handler.ServeHTTP(rr, phase6SensitiveRequest())
		if rr.Code != http.StatusServiceUnavailable {
			t.Fatalf("status=%d body=%s", rr.Code, rr.Body.String())
		}
		releaseRequest()
		<-firstDone

		event := phase6EventWithStatus(t, phase6UsageEvents(t, log, out), http.StatusServiceUnavailable)
		assertEvent(t, event, map[string]any{
			"status": float64(http.StatusServiceUnavailable), "error": usageErrOverloaded, "key_id": "key-1",
		})
		assertPhase6UsagePrivacy(t, event)
	})
}

func phase6Allowlist(usageLogging bool, rateLimit int) *Allowlist {
	return &Allowlist{
		ServiceID:    "srv-phase6",
		Revision:     1,
		UsageLogging: usageLogging,
		Endpoints: []EndpointRule{{
			EndpointID: "ept-phase6", PathPrefix: "/", RequireAuth: true,
			Keys: []KeyRule{{KeyID: "key-1", Token: testToken, RateLimitPerMin: rateLimit}},
		}},
	}
}

func phase6AuthedRequest(method, target, body string) *http.Request {
	req := httptest.NewRequest(method, target, strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+testToken)
	return req
}

func phase6SensitiveRequest() *http.Request {
	req := phase6AuthedRequest(
		http.MethodPost,
		"/v1/chat/completions?query=phase6-query-secret",
		`{"prompt":"phase6-prompt-secret","response":"phase6-body-secret"}`,
	)
	req.RemoteAddr = "198.51.100.77:12345"
	return req
}

func phase6UsageLog(t *testing.T) (*UsageLog, *syncBuffer) {
	t.Helper()
	out := &syncBuffer{}
	log := newUsageLog(out, io.Discard, 64, time.Hour)
	t.Cleanup(log.Close)
	return log, out
}

func phase6UsageEvents(t *testing.T, log *UsageLog, out *syncBuffer) []map[string]any {
	t.Helper()
	log.Close()
	var events []map[string]any
	for _, line := range out.lines() {
		var event map[string]any
		if err := json.Unmarshal([]byte(line), &event); err != nil {
			t.Fatalf("decode usage event: %v\n%s", err, line)
		}
		events = append(events, event)
	}
	return events
}

func phase6EventWithStatus(t *testing.T, events []map[string]any, status int) map[string]any {
	t.Helper()
	for _, event := range events {
		if event["status"] == float64(status) {
			return event
		}
	}
	t.Fatalf("no usage event with status %d: %v", status, events)
	return nil
}

func assertPhase6UsagePrivacy(t *testing.T, event map[string]any) {
	t.Helper()
	encoded, err := json.Marshal(event)
	if err != nil {
		t.Fatal(err)
	}
	text := string(encoded)
	for _, secret := range []string{
		testToken,
		"phase6-prompt-secret",
		"phase6-body-secret",
		"phase6-query-secret",
		"198.51.100.77",
	} {
		if strings.Contains(text, secret) {
			t.Fatalf("usage event leaked %q: %s", secret, text)
		}
	}
	for _, forbidden := range []string{
		"body", "prompt", "response", "query", "host", "client_ip", "authorization", "token",
	} {
		if _, ok := event[forbidden]; ok {
			t.Fatalf("usage event contains forbidden field %q: %v", forbidden, event)
		}
	}
}
