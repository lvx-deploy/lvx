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
	"math"
	"sync"
	"time"
)

// RateLimiter is an in-process per-key token bucket (requests per minute).
type RateLimiter struct {
	mu   sync.Mutex
	keys map[string]*tokenBucket
	now  func() time.Time
}

type tokenBucket struct {
	tokens     float64
	capacity   float64
	refillPerS float64
	last       time.Time
}

// NewRateLimiter returns an empty limiter.
func NewRateLimiter() *RateLimiter {
	return &RateLimiter{
		keys: make(map[string]*tokenBucket),
		now:  time.Now,
	}
}

// Allow reports whether keyID may proceed given rateLimit requests per minute.
func (l *RateLimiter) Allow(keyID string, rateLimit int) bool {
	if l == nil {
		return true
	}
	if rateLimit < 1 {
		rateLimit = 1
	}
	l.mu.Lock()
	defer l.mu.Unlock()

	now := l.now()
	b, ok := l.keys[keyID]
	capacity := float64(rateLimit)
	refillPerS := capacity / 60.0
	if !ok {
		l.keys[keyID] = &tokenBucket{
			tokens:     capacity - 1,
			capacity:   capacity,
			refillPerS: refillPerS,
			last:       now,
		}
		return true
	}

	elapsed := now.Sub(b.last).Seconds()
	if elapsed > 0 {
		b.tokens += elapsed * b.refillPerS
		if b.tokens > b.capacity {
			b.tokens = b.capacity
		}
		b.last = now
	}
	// Update capacity/refill if rate_limit_per_min changed.
	if b.capacity != capacity {
		b.capacity = capacity
		b.refillPerS = refillPerS
		if b.tokens > b.capacity {
			b.tokens = b.capacity
		}
	}
	if b.tokens < 1 {
		return false
	}
	b.tokens--
	return true
}

// RetryAfterSeconds estimates whole seconds until one token is available for bucket
// keyID at rateLimit requests per minute. Call after Allow returned false.
func (l *RateLimiter) RetryAfterSeconds(keyID string, rateLimit int) int {
	if l == nil {
		return rateLimitRetryAfterDefaultSec
	}
	if rateLimit < 1 {
		rateLimit = 1
	}
	l.mu.Lock()
	defer l.mu.Unlock()

	b, ok := l.keys[keyID]
	if !ok {
		return rateLimitRetryAfterDefaultSec
	}
	need := 1.0 - b.tokens
	if need <= 0 {
		return 1
	}
	if b.refillPerS <= 0 {
		return rateLimitRetryAfterDefaultSec
	}
	sec := math.Ceil(need / b.refillPerS)
	if sec < 1 {
		return 1
	}
	if sec > rateLimitRetryAfterMaxSec {
		return rateLimitRetryAfterMaxSec
	}
	return int(sec)
}
