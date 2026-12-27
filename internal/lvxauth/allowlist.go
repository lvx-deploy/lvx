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
	"crypto/subtle"
	"net"
	"strings"
)

// Allowlist is the in-memory auth policy after loading tokens.
type Allowlist struct {
	ServiceID string
	Revision  int64
	// Incomplete means one or more manifest keys could not be resolved. The
	// partial policy still applies to avoid retaining revoked keys, but cannot
	// acknowledge readiness for a cutover.
	Incomplete bool
	// UsageLogging enables one usage event per inference request. It is false
	// unless the manifest opts in, so an absent field never produces events.
	UsageLogging bool
	Endpoints    []EndpointRule
}

// EndpointRule is one hostname/path policy with resolved key tokens.
type EndpointRule struct {
	EndpointID            string
	PathPrefix            string
	Hostname              string
	RequireAuth           bool
	PublicRateLimitPerMin int // PublicRateLimitPerMin applies when RequireAuth is false (0 = sidecar/env default).
	Keys                  []KeyRule
}

// KeyRule is an ACTIVE key with plaintext token held only in memory.
type KeyRule struct {
	KeyID           string
	Token           string
	RateLimitPerMin int
}

// MatchedKey is returned when a Bearer token matches an endpoint key.
type MatchedKey struct {
	KeyID           string
	RateLimitPerMin int
}

// MatchEndpoint selects the best matching endpoint rule for the request.
// Prefer longer path prefixes, then non-empty hostnames. Returns nil when none match.
func (a *Allowlist) MatchEndpoint(host, path string) *EndpointRule {
	if a == nil {
		return nil
	}
	host = normalizeHost(host)
	path = normalizePath(path)

	var best *EndpointRule
	bestPrefixLen := -1
	bestHasHost := false

	for i := range a.Endpoints {
		rule := &a.Endpoints[i]
		if !hostnameMatches(rule.Hostname, host) {
			continue
		}
		if !pathMatches(rule.PathPrefix, path) {
			continue
		}
		prefix := normalizePathPrefix(rule.PathPrefix)
		prefixLen := len(prefix)
		if prefix == "/" {
			prefixLen = 0
		}
		hasHost := strings.TrimSpace(rule.Hostname) != ""
		if best == nil ||
			prefixLen > bestPrefixLen ||
			(prefixLen == bestPrefixLen && hasHost && !bestHasHost) {
			best = rule
			bestPrefixLen = prefixLen
			bestHasHost = hasHost
		}
	}
	return best
}

// AuthenticateBearer validates Authorization against the endpoint's keys.
// Returns the matched key, or ok=false when missing/invalid.
func (r *EndpointRule) AuthenticateBearer(authHeader string) (MatchedKey, bool) {
	if r == nil {
		return MatchedKey{}, false
	}
	token, ok := parseBearerToken(authHeader)
	if !ok {
		return MatchedKey{}, false
	}
	tokenBytes := []byte(token)
	var matched MatchedKey
	found := false
	for _, key := range r.Keys {
		cand := []byte(key.Token)
		if len(cand) != len(tokenBytes) {
			continue
		}
		if subtle.ConstantTimeCompare(cand, tokenBytes) == 1 {
			// Keep scanning equal-length candidates to reduce early-exit timing signal.
			if !found {
				matched = MatchedKey{KeyID: key.KeyID, RateLimitPerMin: key.RateLimitPerMin}
				found = true
			}
		}
	}
	return matched, found
}

func parseBearerToken(header string) (string, bool) {
	header = strings.TrimSpace(header)
	const prefix = "Bearer "
	if len(header) < len(prefix) || !strings.EqualFold(header[:len(prefix)], prefix) {
		return "", false
	}
	token := strings.TrimSpace(header[len(prefix):])
	if token == "" {
		return "", false
	}
	return token, true
}

func normalizeHost(host string) string {
	host = strings.TrimSpace(strings.ToLower(host))
	if h, _, err := net.SplitHostPort(host); err == nil {
		return h
	}
	// Strip trailing colon from IPv6 without port edge cases already handled.
	return strings.TrimSuffix(host, ".")
}

func normalizePath(path string) string {
	if path == "" {
		return "/"
	}
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	if len(path) > 1 {
		path = strings.TrimSuffix(path, "/")
	}
	return path
}

func normalizePathPrefix(prefix string) string {
	prefix = strings.TrimSpace(prefix)
	if prefix == "" {
		return "/"
	}
	return normalizePath(prefix)
}

func hostnameMatches(ruleHost, reqHost string) bool {
	ruleHost = strings.TrimSpace(strings.ToLower(ruleHost))
	if ruleHost == "" {
		return true
	}
	return ruleHost == reqHost
}

func pathMatches(prefix, path string) bool {
	prefix = normalizePathPrefix(prefix)
	path = normalizePath(path)
	if prefix == "/" {
		return true
	}
	if path == prefix {
		return true
	}
	return strings.HasPrefix(path, prefix+"/")
}

// upstreamPath removes the matched endpoint path prefix before forwarding to
// inference. Root ("/") leaves the request path unchanged.
func upstreamPath(pathPrefix, requestPath string) string {
	prefix := normalizePathPrefix(pathPrefix)
	path := normalizePath(requestPath)
	if prefix == "/" {
		return path
	}
	if path == prefix {
		return "/"
	}
	if strings.HasPrefix(path, prefix+"/") {
		return path[len(prefix):]
	}
	return path
}
