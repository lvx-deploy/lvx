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

func TestServiceIdle_ScaleToZeroKeepsEndpointAndKey(t *testing.T) {
	h := NewTestHelper(t)
	projectID, imageID, serviceID := h.setupImageServicePlan(t)
	h.Run("endpoint", "add", serviceID, "--name", "pub", "--with-key", "--yes").AssertSuccess(t)
	h.writeMinimalActiveState(t, projectID, serviceID, imageID, 1, 1, 1.8)

	edit := h.Run("service", "edit", serviceID, "--min-instances", "0", "--max-instances", "0").AssertSuccess(t)
	edit.AssertContains(t, "terminate running instances")
	edit.AssertContains(t, "~   min_instances: 1 -> 0\n~   max_instances: 1 -> 0\n  logging:")

	plan := h.ReadPlanFile()
	if !strings.Contains(plan, "endpoints:") || !strings.Contains(plan, "keys:") {
		t.Fatalf("expected endpoint and key to remain in plan:\n%s", plan)
	}
	if strings.Contains(plan, "on_deploy: DELETE") {
		t.Fatalf("scale-to-zero should not plan endpoint/key delete:\n%s", plan)
	}

	planOut := h.Run("plan").AssertSuccess(t)
	planOut.AssertContains(t, "Update service")
	planOut.AssertContains(t, "~   min_instances: 1 -> 0")
	planOut.AssertContains(t, "~   max_instances: 1 -> 0")
	planOut.AssertNotContains(t, "- scaling:")
	planOut.AssertContains(t, "Create endpoint")
	planOut.AssertContains(t, "Create key")
	planOut.AssertNotContains(t, "Delete endpoint")
	planOut.AssertNotContains(t, "Delete key")
}
