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
	"fmt"
	"io"
	"net/http"
	"sync"
	"sync/atomic"
	"time"
)

const (
	usageEventName       = "inference_request"
	usageTimestampLayout = "2006-01-02T15:04:05.000Z"

	// usageRouteOther buckets any request path outside the known API routes so
	// arbitrary user-supplied URLs never reach the log.
	usageRouteOther  = "other"
	usageMethodOther = "OTHER"

	// statusClientClosedRequest is recorded when the client disconnects before
	// any response status was sent (nginx convention).
	statusClientClosedRequest = 499

	usageQueueSize      = 1024
	usageReportInterval = 30 * time.Second
)

// Usage event error classifications (UsageEvent.Error).
const (
	usageErrUnauthorized          = "unauthorized"
	usageErrRateLimited           = "rate_limited"
	usageErrPreAuthRateLimited    = "pre_auth_rate_limited"
	usageErrFailedAuthRateLimited = "failed_auth_rate_limited"
	usageErrNoRoute               = "no_route"
	usageErrRequestTooLarge       = "request_too_large"
	usageErrOverloaded            = "overloaded"
	usageErrUpstream              = "upstream_error"
	usageErrUpstreamTimeout       = "upstream_timeout"
	usageErrClientDisconnected    = "client_disconnected"
)

// UsageEvent is one completed inference request, written as a single JSON line.
//
// It carries identifiers and counters only - never prompts, responses, headers,
// query strings, hosts, client addresses, or credentials. Optional fields are
// omitted when unknown. Token counts are exactly what the runtime reported in
// its response `usage` object; they are omitted (never estimated) otherwise.
type UsageEvent struct {
	Event             string `json:"event"`
	RequestID         string `json:"request_id,omitempty"`
	RequestBytes      int64  `json:"request_bytes"`
	ResponseBytes     int64  `json:"response_bytes"`
	TTFTMs            *int64 `json:"ttft_ms,omitempty"`
	FinishReason      string `json:"finish_reason,omitempty"`
	CachedInputTokens *int64 `json:"cached_input_tokens,omitempty"`
	ReasoningTokens   *int64 `json:"reasoning_tokens,omitempty"`
	Timestamp         string `json:"timestamp"`
	ServiceID         string `json:"service_id,omitempty"`
	EndpointID        string `json:"endpoint_id,omitempty"`
	KeyID             string `json:"key_id,omitempty"`
	Method            string `json:"method"`
	Route             string `json:"route"`
	Status            int    `json:"status"`
	DurationMs        int64  `json:"duration_ms"`
	TTFBMs            *int64 `json:"ttfb_ms,omitempty"`
	Stream            bool   `json:"stream"`
	InputTokens       *int64 `json:"input_tokens,omitempty"`
	OutputTokens      *int64 `json:"output_tokens,omitempty"`
	TotalTokens       *int64 `json:"total_tokens,omitempty"`
	Error             string `json:"error,omitempty"`
}

// knownUsageRoutes are the API routes recorded verbatim; everything else is "other".
var knownUsageRoutes = map[string]struct{}{
	"/v1/chat/completions":     {},
	"/v1/completions":          {},
	"/v1/embeddings":           {},
	"/v1/models":               {},
	"/v1/responses":            {},
	"/v1/messages":             {},
	"/v1/rerank":               {},
	"/v1/score":                {},
	"/v1/audio/transcriptions": {},
	"/v1/audio/translations":   {},
	"/v1/audio/speech":         {},
	"/v1/images/generations":   {},
	"/v1/images/edits":         {},
}

// normalizeRoute maps a request path (already stripped of the endpoint prefix)
// to a known API route, or "other".
func normalizeRoute(path string) string {
	path = normalizePath(path)
	if _, ok := knownUsageRoutes[path]; ok {
		return path
	}
	return usageRouteOther
}

// normalizeMethod returns the HTTP method when standard, otherwise "OTHER".
// Go's server accepts arbitrary method tokens, which must not reach the log.
func normalizeMethod(method string) string {
	switch method {
	case http.MethodGet, http.MethodPost, http.MethodPut, http.MethodPatch,
		http.MethodDelete, http.MethodHead, http.MethodOptions:
		return method
	default:
		return usageMethodOther
	}
}

// UsageLog writes UsageEvents as JSON lines to out from a single goroutine.
//
// Emit never blocks a request: when the bounded queue is full the event is
// dropped and counted, and write failures are counted and ignored. Both counts
// are reported (throttled) to errOut so operational logs stay separate from
// usage events.
type UsageLog struct {
	out    io.Writer
	errOut io.Writer

	events   chan UsageEvent
	done     chan struct{}
	interval time.Duration

	mu     sync.RWMutex
	closed bool

	dropped atomic.Uint64
	failed  atomic.Uint64
}

// NewUsageLog starts a usage log writing events to out (stdout in lvx-auth) and
// drop/failure notices to errOut (stderr).
func NewUsageLog(out, errOut io.Writer) *UsageLog {
	return newUsageLog(out, errOut, usageQueueSize, usageReportInterval)
}

func newUsageLog(out, errOut io.Writer, queueSize int, reportInterval time.Duration) *UsageLog {
	l := &UsageLog{
		out:      out,
		errOut:   errOut,
		events:   make(chan UsageEvent, queueSize),
		done:     make(chan struct{}),
		interval: reportInterval,
	}
	go l.run()
	return l
}

// Emit queues ev for writing. It never blocks and is safe after Close.
func (l *UsageLog) Emit(ev UsageEvent) {
	if l == nil {
		return
	}
	l.mu.RLock()
	defer l.mu.RUnlock()
	if l.closed {
		return
	}
	select {
	case l.events <- ev:
	default:
		l.dropped.Add(1)
	}
}

// Close drains queued events and stops the writer. It is idempotent.
func (l *UsageLog) Close() {
	if l == nil {
		return
	}
	l.mu.Lock()
	if !l.closed {
		l.closed = true
		close(l.events)
	}
	l.mu.Unlock()
	<-l.done
}

func (l *UsageLog) run() {
	defer close(l.done)
	ticker := time.NewTicker(l.interval)
	defer ticker.Stop()

	var reportedDropped, reportedFailed uint64
	report := func() {
		dropped, failed := l.dropped.Load(), l.failed.Load()
		if dropped == reportedDropped && failed == reportedFailed {
			return
		}
		if l.errOut != nil {
			fmt.Fprintf(l.errOut, "lvx-auth: usage log: %d event(s) dropped, %d write failure(s) so far\n", dropped, failed)
		}
		reportedDropped, reportedFailed = dropped, failed
	}

	for {
		select {
		case ev, ok := <-l.events:
			if !ok {
				report()
				return
			}
			l.write(ev)
		case <-ticker.C:
			report()
		}
	}
}

func (l *UsageLog) write(ev UsageEvent) {
	line, err := json.Marshal(ev)
	if err != nil {
		l.failed.Add(1)
		return
	}
	if _, err := l.out.Write(append(line, '\n')); err != nil {
		l.failed.Add(1)
	}
}
