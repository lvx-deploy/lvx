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
	"net/http"
	"net/http/httputil"
	"net/url"
)

// HandlerOptions configures the auth reverse proxy.
type HandlerOptions struct {
	Upstream   *url.URL
	Store      *AllowlistStore
	HealthPath string
	Limiter    *RateLimiter

	// Allowlist is used only when Store is nil (tests / one-shot handlers).
	Allowlist *Allowlist

	// Usage receives one event per completed inference request when the
	// allowlist enables usage logging. Nil disables usage events.
	Usage *UsageLog

	// HealthChecker overrides upstream readiness probing (tests).
	HealthChecker *upstreamHealthChecker

	// transport overrides the upstream RoundTripper (tests).
	transport http.RoundTripper

	// UpstreamSlots caps concurrent proxy requests (nil → DefaultUpstreamConcurrency).
	UpstreamSlots *UpstreamSlots

	// InFlight observes admitted chat requests without changing proxy behavior.
	InFlight *InFlight

	// MaxProxyBodyBytes caps request bodies on API paths (0 → MaxProxyBodyBytes).
	MaxProxyBodyBytes int64

	// TrustProxy enables X-Forwarded-For client IP for per-IP rate limits.
	TrustProxy bool

	// Per-IP rate limits (0 → defaults in limits.go).
	PreAuthRateLimitPerMin    int
	PublicIPRateLimitPerMin   int
	FailedAuthRateLimitPerMin int
}

// NewHandler returns an http.Handler that authenticates then proxies.
// When Store is set, each request loads the current allowlist snapshot.
//
// /health is answered locally after a quiet upstream readiness probe - ALB
// probes are not reverse-proxied into the inference access log.
func NewHandler(opts HandlerOptions) http.Handler {
	target := opts.Upstream
	proxy := &httputil.ReverseProxy{
		Rewrite: func(r *httputil.ProxyRequest) {
			r.SetURL(target)
		},
		Transport:    opts.transport,
		ErrorHandler: proxyErrorHandler,
	}

	healthPath := opts.HealthPath
	if healthPath == "" {
		healthPath = "/health"
	}

	store := opts.Store
	if store == nil && opts.Allowlist != nil {
		store = NewAllowlistStore(opts.Allowlist)
	}

	health := opts.HealthChecker
	if health == nil {
		health = newUpstreamHealthChecker(opts.Upstream, healthPath)
	}

	slots := opts.UpstreamSlots
	if slots == nil {
		slots = NewUpstreamSlots(DefaultUpstreamConcurrency)
	}
	maxBody := opts.MaxProxyBodyBytes
	if maxBody <= 0 {
		maxBody = MaxProxyBodyBytes
	}

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path := normalizePath(r.URL.Path)
		if path == healthPath {
			if health.healthy(r.Context()) {
				writeHealthOK(w)
				return
			}
			writeHealthUnavailable(w)
			return
		}

		al := store.Load()
		if al == nil {
			writeUnauthorized(w)
			return
		}

		// usage is nil unless this allowlist enables usage logging; every
		// usageRequest method is a no-op on nil. The deferred emit writes
		// exactly one event, including when the proxy aborts the handler.
		usage := newUsageRequest(opts.Usage, al, w, r, path)
		w = usage.writer(w)
		defer usage.emit(r)

		if !applyProxyBodyLimit(w, r, maxBody) {
			usage.fail(usageErrRequestTooLarge)
			return
		}

		usage.countBody(r)

		rule := al.MatchEndpoint(r.Host, path)
		if rule == nil {
			usage.fail(usageErrNoRoute)
			writeUnauthorized(w)
			return
		}
		usage.setEndpoint(rule.EndpointID)
		outReq := r
		outPath := upstreamPath(rule.PathPrefix, path)
		if outPath != path {
			cloned := r.Clone(r.Context())
			u := *r.URL
			u.Path = outPath
			u.RawPath = ""
			cloned.URL = &u
			outReq = cloned
		}
		usage.setRoute(outPath)

		clientIP := clientIP(r, opts.TrustProxy)
		preLimit := opts.ipPreAuthLimitPerMin(rule)
		preAuthBucket := ipRateBucket(ipBucketPrefixPreAuth, clientIP)
		if !allowIPPreAuth(opts.Limiter, clientIP, preLimit) {
			usage.fail(usageErrPreAuthRateLimited)
			retry := rateLimitRetryAfter(opts.Limiter, preAuthBucket, preLimit)
			writePreAuthRateLimited(w, retry)
			return
		}

		denyUnauthorized := func() {
			failedBucket := ipRateBucket(ipBucketPrefixFailed, clientIP)
			failedLimit := opts.ipFailedAuthLimitPerMin()
			if !allowIPFailedAuth(opts.Limiter, clientIP, failedLimit) {
				usage.fail(usageErrFailedAuthRateLimited)
				retry := rateLimitRetryAfter(opts.Limiter, failedBucket, failedLimit)
				writeFailedAuthRateLimited(w, retry)
				return
			}
			usage.fail(usageErrUnauthorized)
			writeUnauthorized(w)
		}

		serve := func() {
			if !slots.TryAcquire() {
				usage.fail(usageErrOverloaded)
				writeOverloaded(w)
				return
			}
			defer slots.Release()
			usage.prepare(outReq)
			if r.Method == http.MethodPost && outPath == "/v1/chat/completions" {
				defer opts.InFlight.begin()()
			}
			usage.setInFlight(true)
			proxy.ServeHTTP(w, outReq)
			usage.finishBody()
			usage.setInFlight(false)
		}
		if !rule.RequireAuth {
			serve()
			return
		}
		if len(rule.Keys) == 0 {
			denyUnauthorized()
			return
		}
		matched, ok := rule.AuthenticateBearer(r.Header.Get("Authorization"))
		if !ok {
			denyUnauthorized()
			return
		}
		usage.setKey(matched.KeyID)
		if opts.Limiter != nil && !opts.Limiter.Allow(matched.KeyID, matched.RateLimitPerMin) {
			usage.fail(usageErrRateLimited)
			retry := rateLimitRetryAfter(opts.Limiter, matched.KeyID, matched.RateLimitPerMin)
			writeRateLimited(w, retry)
			return
		}
		serve()
	})
}
