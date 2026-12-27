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
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync/atomic"
	"testing"
	"time"
)

func TestUpstreamHealthChecker_PositiveCache(t *testing.T) {
	var hits atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(upstream.Close)

	u, err := url.Parse(upstream.URL)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 8, 16, 12, 0, 0, 0, time.UTC)
	c := newUpstreamHealthChecker(u, "/health")
	c.now = func() time.Time { return now }
	c.positiveTTL = time.Minute

	if !c.healthy(context.Background()) {
		t.Fatal("expected healthy")
	}
	if hits.Load() != 1 {
		t.Fatalf("hits=%d", hits.Load())
	}
	now = now.Add(55 * time.Second)
	if !c.healthy(context.Background()) {
		t.Fatal("cached healthy")
	}
	if hits.Load() != 1 {
		t.Fatalf("cache miss hits=%d", hits.Load())
	}
	now = now.Add(10 * time.Second)
	if !c.healthy(context.Background()) {
		t.Fatal("refresh healthy")
	}
	if hits.Load() != 2 {
		t.Fatalf("after TTL hits=%d want 2", hits.Load())
	}
}

func TestUpstreamHealthChecker_NegativeCacheExpiresFast(t *testing.T) {
	var hits atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := hits.Add(1)
		if n == 1 {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(upstream.Close)

	u, err := url.Parse(upstream.URL)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 8, 16, 12, 0, 0, 0, time.UTC)
	c := newUpstreamHealthChecker(u, "/health")
	c.now = func() time.Time { return now }
	c.negativeTTL = 5 * time.Second

	if c.healthy(context.Background()) {
		t.Fatal("expected unhealthy")
	}
	now = now.Add(4 * time.Second)
	if c.healthy(context.Background()) {
		t.Fatal("negative cache should hold")
	}
	if hits.Load() != 1 {
		t.Fatalf("hits=%d", hits.Load())
	}
	now = now.Add(2 * time.Second)
	if !c.healthy(context.Background()) {
		t.Fatal("expected recovery after negative TTL")
	}
	if hits.Load() != 2 {
		t.Fatalf("hits=%d want 2", hits.Load())
	}
}
