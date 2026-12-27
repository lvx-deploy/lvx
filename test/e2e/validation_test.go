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
	"testing"
)

func TestValidation_ProjectInitRejectsInvalidRegion(t *testing.T) {
	h := NewTestHelper(t)
	out := h.Run("project", "init", "--name", "demo", "--region", "not-a-region")
	out.AssertFailed(t)
	out.AssertContains(t, "invalid AWS region")
	if h.PlanFileExists() {
		t.Fatal("invalid init should not write lvx-plan.yaml")
	}
}

func TestValidation_ProjectEditRejectsInvalidRegion(t *testing.T) {
	h := NewTestHelper(t)
	h.InitProject("demo", "us-west-2").AssertSuccess(t)

	out := h.Run("project", "edit", "--region", "bad")
	out.AssertFailed(t)
	out.AssertContains(t, "invalid AWS region")
}

func TestValidation_PreflightReportsNotBootstrapped(t *testing.T) {
	h := NewTestHelper(t)
	h.InitProject("demo", "us-west-2").AssertSuccess(t)

	out := h.Run("preflight")
	out.AssertFailed(t)
	out.AssertContains(t, "not bootstrapped")
	out.AssertContains(t, "lvx project bootstrap")
}
