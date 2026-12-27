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

const (
	ipBucketPrefixPreAuth = "pre:"
	ipBucketPrefixFailed  = "fail:"
)

func (o HandlerOptions) ipPreAuthLimitPerMin(rule *EndpointRule) int {
	if rule != nil && !rule.RequireAuth {
		if rule.PublicRateLimitPerMin > 0 {
			return rule.PublicRateLimitPerMin
		}
		if o.PublicIPRateLimitPerMin > 0 {
			return o.PublicIPRateLimitPerMin
		}
		return DefaultPublicIPRateLimitPerMin
	}
	if o.PreAuthRateLimitPerMin > 0 {
		return o.PreAuthRateLimitPerMin
	}
	return DefaultPreAuthRateLimitPerMin
}

func (o HandlerOptions) ipFailedAuthLimitPerMin() int {
	if o.FailedAuthRateLimitPerMin > 0 {
		return o.FailedAuthRateLimitPerMin
	}
	return DefaultFailedAuthRateLimitPerMin
}

func allowIPPreAuth(lim *RateLimiter, ip string, limitPerMin int) bool {
	if lim == nil {
		return true
	}
	return lim.Allow(ipRateBucket(ipBucketPrefixPreAuth, ip), limitPerMin)
}

func allowIPFailedAuth(lim *RateLimiter, ip string, limitPerMin int) bool {
	if lim == nil {
		return true
	}
	return lim.Allow(ipRateBucket(ipBucketPrefixFailed, ip), limitPerMin)
}

func rateLimitRetryAfter(lim *RateLimiter, bucketKey string, limitPerMin int) int {
	if lim == nil {
		return rateLimitRetryAfterDefaultSec
	}
	return lim.RetryAfterSeconds(bucketKey, limitPerMin)
}
