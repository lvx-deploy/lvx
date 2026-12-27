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
	"crypto/rand"
	"encoding/hex"
	"errors"
	"io"
	"log"
	"net"
	"net/http"
	"strings"
	"sync/atomic"
	"time"

	"lvx-deploy/internal/defaults"
)

// usageRequest tracks one request for its usage event. It wraps the
// ResponseWriter to observe status and first-byte time without touching the
// body, and emits exactly one event from emit (deferred by the handler).
//
// All methods are safe on a nil receiver, which is how disabled usage logging
// (or an excluded path) is represented.
type usageRequest struct {
	http.ResponseWriter

	requestID     string
	requestBytes  atomic.Int64
	responseBytes int64
	log           *UsageLog
	serviceID     string
	start         time.Time
	method        string
	route         string

	endpointID string
	keyID      string
	errKind    string

	status         int
	statusOverride int
	wroteHeader    bool
	ttfb           time.Duration
	stream         bool
	inFlight       bool

	// stripUsage is set when lvx-auth added stream_options.include_usage on the
	// client's behalf; the resulting usage-only chunk is hidden from the client.
	stripUsage bool
	sse        *sseFilter
	tail       *tailBuffer
}

// newUsageRequest returns nil unless usage logging is enabled in the current
// allowlist snapshot. Health probes are filtered by the caller; the ALB
// bootstrap routing path is excluded here.
func newUsageRequest(usage *UsageLog, al *Allowlist, w http.ResponseWriter, r *http.Request, path string) *usageRequest {
	if usage == nil || al == nil || !al.UsageLogging {
		return nil
	}
	if strings.HasPrefix(path, defaults.ServiceBootstrapHTTPPathPrefix) {
		return nil
	}
	var id [16]byte
	if _, err := rand.Read(id[:]); err != nil {
		return nil
	}
	return &usageRequest{
		requestID:      "req-" + hex.EncodeToString(id[:]),
		ResponseWriter: w,
		log:            usage,
		serviceID:      al.ServiceID,
		start:          time.Now(),
		method:         normalizeMethod(r.Method),
		route:          normalizeRoute(path),
	}
}

func (u *usageRequest) writer(w http.ResponseWriter) http.ResponseWriter {
	if u == nil {
		return w
	}
	return u
}

func (u *usageRequest) setRoute(path string) {
	if u != nil {
		u.route = normalizeRoute(path)
	}
}

func (u *usageRequest) setEndpoint(id string) {
	if u != nil {
		u.endpointID = id
	}
}

func (u *usageRequest) setKey(id string) {
	if u != nil {
		u.keyID = id
	}
}

func (u *usageRequest) fail(kind string) {
	if u != nil {
		u.errKind = kind
	}
}

// setInFlight marks the span during which the reverse proxy owns the response.
// If the proxy aborts the handler (panic), inFlight stays true for emit.
func (u *usageRequest) setInFlight(v bool) {
	if u != nil {
		u.inFlight = v
	}
}

// prepare lets lvx-auth request stream usage from the runtime before the
// request is proxied. Called only for authenticated requests on enabled services.
func (u *usageRequest) prepare(req *http.Request) {
	if u != nil && injectStreamUsage(req, u.route) {
		u.stripUsage = true
	}
}

func (u *usageRequest) markHeader(code int) {
	u.Header().Set("X-Request-ID", u.requestID)
	u.wroteHeader = true
	u.status = code
	u.ttfb = time.Since(u.start)
	ct := mediaType(u.Header().Get("Content-Type"))
	u.stream = ct == "text/event-stream"

	// Only successful, uncompressed bodies are inspected for runtime-reported
	// token usage; anything else leaves token counts unknown.
	enc := u.Header().Get("Content-Encoding")
	if code < 200 || code >= 300 || u.method == http.MethodHead || (enc != "" && !strings.EqualFold(enc, "identity")) {
		return
	}
	switch {
	case u.stream:
		// A fixed Content-Length would be invalidated by dropping bytes.
		strip := u.stripUsage && u.Header().Get("Content-Length") == ""
		u.sse = &sseFilter{strip: strip}
		if u.method == http.MethodPost && u.route == "/v1/chat/completions" {
			u.sse.start = u.start
		}
	case ct == "application/json" || strings.HasSuffix(ct, "+json"):
		u.tail = &tailBuffer{}
	}
}

// WriteHeader records the first final status, then forwards it.
func (u *usageRequest) WriteHeader(code int) {
	// 1xx informational responses (except 101) are not the final status.
	if !u.wroteHeader && (code < 100 || code >= 200 || code == http.StatusSwitchingProtocols) {
		u.markHeader(code)
	}
	u.ResponseWriter.WriteHeader(code)
}

func (u *usageRequest) Write(b []byte) (int, error) {
	if !u.wroteHeader {
		u.markHeader(http.StatusOK)
	}
	switch {
	case u.sse != nil:
		out := u.sse.feed(b)
		if !u.sse.strip {
			return u.writeBody(b)
		}
		if len(out) > 0 {
			if _, err := u.writeBody(out); err != nil {
				return 0, err
			}
		}
		return len(b), nil
	case u.tail != nil:
		u.tail.write(b)
	}
	return u.writeBody(b)
}

func (u *usageRequest) writeBody(b []byte) (int, error) {
	n, err := u.ResponseWriter.Write(b)
	if u.method != http.MethodHead {
		u.responseBytes += int64(n)
	}
	return n, err
}

type usageCountingBody struct {
	io.ReadCloser
	count *atomic.Int64
}

func (b usageCountingBody) Read(p []byte) (int, error) {
	n, err := b.ReadCloser.Read(p)
	b.count.Add(int64(n))
	return n, err
}
func (u *usageRequest) countBody(r *http.Request) {
	if u != nil && r.Body != nil && r.Body != http.NoBody {
		r.Body = usageCountingBody{r.Body, &u.requestBytes}
	}
}

// finishBody forwards any held-back partial event once the proxy has finished
// copying the response, so stripping never truncates a stream.
func (u *usageRequest) finishBody() {
	if u == nil || u.sse == nil {
		return
	}
	if rest := u.sse.flush(); len(rest) > 0 {
		_, _ = u.writeBody(rest)
	}
}

func (u *usageRequest) responseTokens() (usageTokens, bool) {
	switch {
	case u.sse != nil:
		return u.sse.tokens, u.sse.have
	case u.tail != nil:
		return u.tail.tokens()
	}
	return usageTokens{}, false
}

// Flush keeps SSE streaming working through the wrapper.
func (u *usageRequest) Flush() {
	if !u.wroteHeader {
		u.markHeader(http.StatusOK)
	}
	_ = http.NewResponseController(u.ResponseWriter).Flush()
}

// Unwrap lets http.ResponseController reach Hijack and deadline controls.
func (u *usageRequest) Unwrap() http.ResponseWriter {
	return u.ResponseWriter
}

// emit writes the single usage event for the request. It never panics and does
// not recover, so a proxy abort (http.ErrAbortHandler) still propagates.
func (u *usageRequest) emit(r *http.Request) {
	if u == nil {
		return
	}
	kind := u.errKind
	if kind == "" {
		switch {
		case r.Context().Err() != nil:
			kind = usageErrClientDisconnected
		case u.inFlight, u.status >= http.StatusInternalServerError:
			kind = usageErrUpstream
		}
	}

	status := u.status
	switch {
	case u.statusOverride != 0:
		status = u.statusOverride
	case !u.wroteHeader && kind == usageErrClientDisconnected:
		status = statusClientClosedRequest
	case !u.wroteHeader:
		status = http.StatusOK
	}

	ev := UsageEvent{
		Event:     usageEventName,
		RequestID: u.requestID, RequestBytes: u.requestBytes.Load(), ResponseBytes: u.responseBytes,
		Timestamp:  u.start.UTC().Format(usageTimestampLayout),
		ServiceID:  u.serviceID,
		EndpointID: u.endpointID,
		KeyID:      u.keyID,
		Method:     u.method,
		Route:      u.route,
		Status:     status,
		DurationMs: time.Since(u.start).Milliseconds(),
		Stream:     u.stream,
		Error:      kind,
	}
	if u.wroteHeader {
		ms := u.ttfb.Milliseconds()
		ev.TTFBMs = &ms
	}
	if tok, ok := u.responseTokens(); ok {
		ev.InputTokens, ev.OutputTokens, ev.TotalTokens = tok.input, tok.output, tok.total
		ev.CachedInputTokens, ev.ReasoningTokens = tok.cached, tok.reasoning
	}
	if u.sse != nil {
		ev.TTFTMs, ev.FinishReason = u.sse.ttft, u.sse.finish
	}
	if u.tail != nil && u.method == http.MethodPost && u.route == "/v1/chat/completions" && u.tail.total <= usageTailWindow {
		_, ev.FinishReason = chatChoice(u.tail.buf)
	}
	u.log.Emit(ev)
}

// proxyErrorHandler classifies failures for the usage event. Request bodies
// whose size is unknown up front can cross the MaxBytesReader limit while the
// reverse proxy is streaming them; keep those on the same documented 413 path
// as requests rejected from Content-Length. Other failures retain
// ReverseProxy's default behavior (log, then 502).
func proxyErrorHandler(w http.ResponseWriter, r *http.Request, err error) {
	var maxBytesErr *http.MaxBytesError
	if errors.As(err, &maxBytesErr) {
		if u, ok := w.(*usageRequest); ok {
			u.fail(usageErrRequestTooLarge)
		}
		writeRequestTooLarge(w)
		return
	}

	log.Printf("http: proxy error: %v", err)
	if u, ok := w.(*usageRequest); ok {
		switch {
		case r.Context().Err() != nil:
			u.fail(usageErrClientDisconnected)
			u.statusOverride = statusClientClosedRequest
		case isTimeout(err):
			u.fail(usageErrUpstreamTimeout)
		default:
			u.fail(usageErrUpstream)
		}
	}
	w.WriteHeader(http.StatusBadGateway)
}

func isTimeout(err error) bool {
	if errors.Is(err, context.DeadlineExceeded) {
		return true
	}
	var netErr net.Error
	return errors.As(err, &netErr) && netErr.Timeout()
}
