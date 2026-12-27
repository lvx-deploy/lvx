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
	"net"
	"net/http"
	"strings"
)

const ipBucketUnknown = "unknown"

// clientIP returns the client address used for per-IP rate limits.
// When trustProxy is true, the first hop in X-Forwarded-For is used (ALB → instance).
func clientIP(r *http.Request, trustProxy bool) string {
	if trustProxy {
		if ip := firstForwardedClientIP(r.Header.Get("X-Forwarded-For")); ip != "" {
			return ip
		}
	}
	return hostFromRemoteAddr(r.RemoteAddr)
}

func firstForwardedClientIP(xff string) string {
	xff = strings.TrimSpace(xff)
	if xff == "" {
		return ""
	}
	first, _, _ := strings.Cut(xff, ",")
	first = strings.TrimSpace(first)
	if first == "" {
		return ""
	}
	if host, _, err := net.SplitHostPort(first); err == nil {
		first = host
	}
	if net.ParseIP(first) == nil {
		return ""
	}
	return first
}

func hostFromRemoteAddr(remote string) string {
	remote = strings.TrimSpace(remote)
	if remote == "" {
		return ipBucketUnknown
	}
	host, _, err := net.SplitHostPort(remote)
	if err != nil {
		if net.ParseIP(remote) != nil {
			return remote
		}
		return ipBucketUnknown
	}
	if host == "" {
		return ipBucketUnknown
	}
	return host
}

func ipRateBucket(prefix, ip string) string {
	if ip == "" {
		ip = ipBucketUnknown
	}
	return prefix + ip
}
