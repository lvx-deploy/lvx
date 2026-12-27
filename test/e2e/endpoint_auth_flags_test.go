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

package e2e

import (
	"strings"
	"testing"
)

func TestEndpointAuthFlags(t *testing.T) {
	h := NewTestHelper(t)
	_, _, service := h.setupImageServicePlan(t)
	h.Run("endpoint", "add", service, "--name", "bad", "--require-auth=false", "--with-key", "--yes").AssertFailed(t)
	h.Run("endpoint", "add", service, "--name", "bad", "--public-rate-limit", "40", "--yes").AssertFailed(t)
	h.Run("endpoint", "add", service, "--name", "api", "--yes").AssertSuccess(t)
	plan := h.ReadPlanFile()
	if !strings.Contains(plan, "require_auth: true") {
		t.Fatalf("default should require auth: %s", plan)
	}
	h.Run("endpoint", "edit", "api", "--require-auth=false", "--public-rate-limit", "40", "--yes").AssertSuccess(t)
	plan = h.ReadPlanFile()
	if !strings.Contains(plan, "require_auth: false") || !strings.Contains(plan, "public_rate_limit_per_min: 40") {
		t.Fatalf("anonymous setting missing: %s", plan)
	}
	h.Run("endpoint", "edit", "api", "--desc", "changed", "--yes").AssertSuccess(t)
	if !strings.Contains(h.ReadPlanFile(), "require_auth: false") {
		t.Fatal("omitted flag changed auth")
	}
	h.Run("endpoint", "edit", "api", "--public-rate-limit", "50", "--yes").AssertSuccess(t)
	h.Run("endpoint", "edit", "api", "--require-auth=true", "--yes").AssertSuccess(t)
	plan = h.ReadPlanFile()
	if !strings.Contains(plan, "require_auth: true") || strings.Contains(plan, "public_rate_limit_per_min: 40") {
		t.Fatalf("authentication not restored: %s", plan)
	}
	result := h.Run("endpoint", "edit", "api", "--public", "--yes")
	if result.ExitCode == 0 || !strings.Contains(result.Output, "unknown flag") {
		t.Fatalf("old flag accepted: %s", result.Output)
	}
}

func TestEndpointAuthAnonymousOnAdd(t *testing.T) {
	h := NewTestHelper(t)
	_, _, service := h.setupImageServicePlan(t)
	h.Run("endpoint", "add", service, "--name", "api", "--require-auth=false", "--public-rate-limit", "40", "--yes").AssertSuccess(t)
	plan := h.ReadPlanFile()
	if !strings.Contains(plan, "require_auth: false") || !strings.Contains(plan, "public_rate_limit_per_min: 40") || strings.Contains(plan, "\n    public:") {
		t.Fatalf("anonymous endpoint not saved correctly: %s", plan)
	}
}
