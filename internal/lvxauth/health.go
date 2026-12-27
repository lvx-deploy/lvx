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
	"io"
	"net/http"
	"net/url"
	"sync"
	"time"
)

const (
	defaultHealthProbeTimeout = 2 * time.Second
	// Cache successful upstream probes so ALB's 30s interval does not hit
	// inference access logs 1:1. Failures use a short TTL so recovery is prompt.
	defaultHealthPositiveTTL = time.Minute
	defaultHealthNegativeTTL = 5 * time.Second
)

// upstreamHealthChecker probes the inference upstream /health without
// reverse-proxying ALB traffic into the upstream access log path.
type upstreamHealthChecker struct {
	client      *http.Client
	probeURL    string
	positiveTTL time.Duration
	negativeTTL time.Duration
	now         func() time.Time

	mu        sync.Mutex
	ok        bool
	checkedAt time.Time
	inflight  *healthProbe
}

type healthProbe struct {
	done chan struct{}
	ok   bool
}

func newUpstreamHealthChecker(upstream *url.URL, healthPath string) *upstreamHealthChecker {
	if upstream == nil {
		return nil
	}
	path := healthPath
	if path == "" {
		path = "/health"
	}
	u := *upstream
	u.Path = path
	u.RawQuery = ""
	u.Fragment = ""
	return &upstreamHealthChecker{
		client: &http.Client{
			Timeout: defaultHealthProbeTimeout,
			// Never follow redirects for readiness probes.
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
		probeURL:    u.String(),
		positiveTTL: defaultHealthPositiveTTL,
		negativeTTL: defaultHealthNegativeTTL,
		now:         time.Now,
	}
}

func (c *upstreamHealthChecker) healthy(ctx context.Context) bool {
	if c == nil {
		return false
	}

	c.mu.Lock()
	now := c.now()
	ttl := c.negativeTTL
	if c.ok {
		ttl = c.positiveTTL
	}
	if !c.checkedAt.IsZero() && now.Sub(c.checkedAt) < ttl {
		ok := c.ok
		c.mu.Unlock()
		return ok
	}
	if p := c.inflight; p != nil {
		c.mu.Unlock()
		select {
		case <-ctx.Done():
			return false
		case <-p.done:
			return p.ok
		}
	}
	p := &healthProbe{done: make(chan struct{})}
	c.inflight = p
	c.mu.Unlock()

	ok := c.probe(ctx)
	p.ok = ok
	close(p.done)

	c.mu.Lock()
	c.ok = ok
	c.checkedAt = c.now()
	c.inflight = nil
	c.mu.Unlock()
	return ok
}

func (c *upstreamHealthChecker) probe(ctx context.Context) bool {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.probeURL, nil)
	if err != nil {
		return false
	}
	req.Header.Set("User-Agent", "lvx-auth-health")
	resp, err := c.client.Do(req)
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1024))
	return resp.StatusCode >= 200 && resp.StatusCode < 300
}

func writeHealthOK(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = io.WriteString(w, "ok\n")
}

func writeHealthUnavailable(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.WriteHeader(http.StatusServiceUnavailable)
	_, _ = io.WriteString(w, "upstream unavailable\n")
}
