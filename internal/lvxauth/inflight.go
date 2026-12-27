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
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"sync"
	"sync/atomic"
	"time"
)

const inFlightMetricsAddress = "127.0.0.1:9199"

// InFlight counts chat requests admitted to the upstream proxy. It includes
// streaming responses until proxying finishes, fails, or the client disconnects.
// It does not count requests rejected before an upstream slot is acquired.
type InFlight struct {
	active         atomic.Int64
	mu             sync.Mutex
	last           time.Time
	windowStart    time.Time
	area           float64
	fullWindow     bool
	completedStart time.Time
	completedMean  float64
	clock          func() time.Time
}

func (g *InFlight) begin() func() {
	if g == nil {
		return func() {}
	}
	g.change(1)
	return func() { g.change(-1) }
}

func (g *InFlight) now() time.Time {
	if g.clock != nil {
		return g.clock().UTC()
	}
	return time.Now().UTC()
}

// advance integrates the current count across fixed UTC minute boundaries.
// The first partial window and any window after a backwards clock jump are
// excluded rather than interpreted as zero traffic.
func (g *InFlight) advance(now time.Time) {
	if g.last.IsZero() || now.Before(g.last) {
		g.last, g.windowStart, g.area = now, now.Truncate(time.Minute), 0
		g.fullWindow = now.Equal(g.windowStart)
		g.completedStart = time.Time{}
		return
	}
	for !now.Before(g.windowStart.Add(time.Minute)) {
		end := g.windowStart.Add(time.Minute)
		g.area += float64(g.active.Load()) * end.Sub(g.last).Seconds()
		if g.fullWindow {
			g.completedStart = g.windowStart
			g.completedMean = g.area / time.Minute.Seconds()
		} else {
			g.completedStart = time.Time{}
		}
		g.windowStart, g.last, g.area, g.fullWindow = end, end, 0, true
	}
	g.area += float64(g.active.Load()) * now.Sub(g.last).Seconds()
	g.last = now
}

func (g *InFlight) change(delta int64) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.advance(g.now())
	g.active.Add(delta)
}

// CompletedMinute returns the time-weighted mean over the previous complete
// UTC minute. It is unavailable until the process has observed a full minute.
func (g *InFlight) CompletedMinute() (float64, time.Time, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.advance(g.now())
	return g.completedMean, g.completedStart, !g.completedStart.IsZero()
}

// Value returns the number of admitted chat requests currently being proxied.
func (g *InFlight) Value() int64 {
	return g.active.Load()
}

// inFlightMetricsHandler exposes only the current aggregate; it must be served
// on a loopback-only listener. A missing endpoint is not an idle measurement.
func inFlightMetricsHandler(g *InFlight) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/metrics" {
			http.NotFound(w, r)
			return
		}
		if g == nil {
			http.Error(w, "in-flight metrics unavailable", http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		_ = json.NewEncoder(w).Encode(struct {
			ChatRequestsInFlight int64 `json:"chat_requests_in_flight"`
		}{ChatRequestsInFlight: g.Value()})
	})
}

// localStatusHandler is reachable only on loopback. The revision reflects the
// policy actually installed in memory, not merely the manifest written to S3.
func localStatusHandler(g *InFlight, store *AllowlistStore) http.Handler {
	metrics := inFlightMetricsHandler(g)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/auth-revision" {
			metrics.ServeHTTP(w, r)
			return
		}
		if r.Method != http.MethodGet {
			http.NotFound(w, r)
			return
		}
		policy := store.Load()
		if policy == nil || policy.Incomplete {
			http.Error(w, "auth policy unavailable", http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		_ = json.NewEncoder(w).Encode(struct {
			Revision int64 `json:"revision"`
		}{Revision: policy.Revision})
	})
}

func startInFlightMetrics(g *InFlight, store *AllowlistStore) (*http.Server, error) {
	if g == nil {
		return nil, fmt.Errorf("in-flight metrics counter is not configured")
	}
	listener, err := net.Listen("tcp4", inFlightMetricsAddress)
	if err != nil {
		return nil, err
	}
	server := &http.Server{
		Handler:           localStatusHandler(g, store),
		ReadHeaderTimeout: 5 * time.Second,
	}
	go func() {
		if err := server.Serve(listener); err != nil && !errors.Is(err, http.ErrServerClosed) {
			fmt.Fprintf(os.Stderr, "lvx-auth: in-flight metrics stopped: %v\n", err)
		}
	}()
	return server, nil
}
