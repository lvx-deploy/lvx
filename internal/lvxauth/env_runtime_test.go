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

func TestLoadRuntimeEnvCloudDefaults(t *testing.T) {
	t.Setenv("LVX_TRUST_PROXY", "")
	t.Setenv("LVX_PRE_AUTH_RATE_LIMIT_PER_MIN", "")
	env := LoadRuntimeEnv(true)
	if !env.TrustProxy {
		t.Fatal("cloud mode should trust proxy by default")
	}
	if env.PreAuthRateLimitPerMin != DefaultPreAuthRateLimitPerMin {
		t.Fatalf("pre=%d", env.PreAuthRateLimitPerMin)
	}
}

func TestLoadRuntimeEnvFileDefaults(t *testing.T) {
	t.Setenv("LVX_TRUST_PROXY", "")
	env := LoadRuntimeEnv(false)
	if env.TrustProxy {
		t.Fatal("file mode should not trust proxy by default")
	}
}

func TestLoadRuntimeEnvOverrides(t *testing.T) {
	t.Setenv("LVX_TRUST_PROXY", "0")
	t.Setenv("LVX_FAILED_AUTH_RATE_LIMIT_PER_MIN", "99")
	env := LoadRuntimeEnv(true)
	if env.TrustProxy {
		t.Fatal("expected trust override off")
	}
	if env.FailedAuthRateLimitPerMin != 99 {
		t.Fatalf("failed=%d", env.FailedAuthRateLimitPerMin)
	}
}
