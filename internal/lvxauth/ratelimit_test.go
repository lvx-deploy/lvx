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

import "testing"

func TestRateLimiterRetryAfterSecondsAfterDeny(t *testing.T) {
	t.Parallel()
	lim := NewRateLimiter()
	const key = "key-1"
	if !lim.Allow(key, 60) {
		t.Fatal("first request should pass")
	}
	for i := 0; i < 59; i++ {
		if !lim.Allow(key, 60) {
			t.Fatalf("request %d should pass", i+2)
		}
	}
	if lim.Allow(key, 60) {
		t.Fatal("expected deny")
	}
	retry := lim.RetryAfterSeconds(key, 60)
	if retry < 1 || retry > rateLimitRetryAfterMaxSec {
		t.Fatalf("retry=%d out of range", retry)
	}
}
