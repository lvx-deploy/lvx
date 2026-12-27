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

func TestProjectDelete_BlockedWhenLiveServiceInState(t *testing.T) {
	h := NewTestHelper(t)
	projectID, imageID, serviceID := h.setupImageServicePlan(t)
	h.writeMinimalActiveState(t, projectID, serviceID, imageID, 0, 0, 0)

	out := h.Run("project", "delete", "--yes")
	out.AssertFailed(t)
	out.AssertContains(t, "deployed components remain")
	out.AssertContains(t, "service:")
	out.AssertContains(t, "project delete --cascade")
}

func TestProjectDelete_CascadePlansDeployedAndPlanOnlyComponents(t *testing.T) {
	h := NewTestHelper(t)
	projectID, imageID, serviceID := h.setupImageServicePlan(t)
	h.Run("endpoint", "add", serviceID, "--name", "pub", "--yes").AssertSuccess(t)
	h.writeMinimalActiveState(t, projectID, serviceID, imageID, 0, 0, 0)

	out := h.Run("project", "delete", "--cascade", "--yes").AssertSuccess(t)
	out.AssertContains(t, "Cascade delete:")
	out.AssertContains(t, "service:")
	out.AssertContains(t, "Planned but not yet deployed")
	out.AssertContains(t, "endpoint:")
	out.AssertContains(t, "planned for deletion")

	plan := h.ReadPlanFile()
	if !strings.Contains(plan, "on_deploy: DELETE") {
		t.Fatalf("expected DELETE intents after cascade:\n%s", plan)
	}
}
