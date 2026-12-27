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
	"os"
	"strconv"
	"strings"
)

// RuntimeEnv holds sidecar tuning from the environment (see abuse-protection docs).
type RuntimeEnv struct {
	TrustProxy                bool
	PreAuthRateLimitPerMin    int
	PublicIPRateLimitPerMin   int
	FailedAuthRateLimitPerMin int
}

// LoadRuntimeEnv reads LVX_* tuning vars. cloudMode is true when lvx-auth loads
// allowlists from S3 (instance boot); file mode defaults TrustProxy to false.
func LoadRuntimeEnv(cloudMode bool) RuntimeEnv {
	trustDefault := cloudMode
	if v, ok := envBool("LVX_TRUST_PROXY"); ok {
		trustDefault = v
	}
	return RuntimeEnv{
		TrustProxy:                trustDefault,
		PreAuthRateLimitPerMin:    envIntOr("LVX_PRE_AUTH_RATE_LIMIT_PER_MIN", DefaultPreAuthRateLimitPerMin),
		PublicIPRateLimitPerMin:   envIntOr("LVX_PUBLIC_IP_RATE_LIMIT_PER_MIN", DefaultPublicIPRateLimitPerMin),
		FailedAuthRateLimitPerMin: envIntOr("LVX_FAILED_AUTH_RATE_LIMIT_PER_MIN", DefaultFailedAuthRateLimitPerMin),
	}
}

func envIntOr(key string, fallback int) int {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return fallback
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < 1 {
		return fallback
	}
	return n
}

func envBool(key string) (bool, bool) {
	v := strings.TrimSpace(strings.ToLower(os.Getenv(key)))
	if v == "" {
		return false, false
	}
	switch v {
	case "1", "true", "yes", "on":
		return true, true
	case "0", "false", "no", "off":
		return false, true
	default:
		return false, true
	}
}
