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

import "time"

const (
	// MaxProxyBodyBytes caps request bodies on non-health API paths before proxying.
	MaxProxyBodyBytes = 32 << 20 // 32 MiB

	// DefaultUpstreamConcurrency limits in-flight upstream proxy requests per instance.
	DefaultUpstreamConcurrency = 32

	// DefaultPreAuthRateLimitPerMin is the per-IP token bucket before Bearer auth.
	DefaultPreAuthRateLimitPerMin = 300

	// DefaultPublicIPRateLimitPerMin is the per-IP limit on require_auth=false routes.
	DefaultPublicIPRateLimitPerMin = 60

	// DefaultFailedAuthRateLimitPerMin caps failed Bearer attempts per IP per minute.
	DefaultFailedAuthRateLimitPerMin = 30

	// AuthReadHeaderTimeout bounds time to read request headers (slowloris mitigation).
	AuthReadHeaderTimeout = 10 * time.Second

	// AuthIdleTimeout closes idle keep-alive connections.
	AuthIdleTimeout = 120 * time.Second

	// AuthMaxHeaderBytes caps total request header size.
	AuthMaxHeaderBytes = 1 << 20 // 1 MiB

	// overloadedRetryAfterSec is the Retry-After value on 503 overload responses.
	overloadedRetryAfterSec = "5"

	// rateLimitRetryAfterMaxSec caps Retry-After on 429 responses (per-minute buckets).
	rateLimitRetryAfterMaxSec = 60

	// rateLimitRetryAfterDefaultSec is used when the bucket state is unknown.
	rateLimitRetryAfterDefaultSec = 60
)
