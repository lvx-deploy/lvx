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

func TestPlanDiff_InitShapeShowsFoundationAndPartialCoverageNote(t *testing.T) {
	h := NewTestHelper(t)
	h.InitProject("e2e-plan-diff", "us-west-2").AssertSuccess(t)
	h.Run("credentials", "add", "dockerhub", "--username", "e2e-docker").AssertSuccess(t)

	out := h.RunWithEnv([]string{"NO_COLOR=1"}, "plan")
	out.AssertSuccess(t)
	combined := out.Output

	if !strings.Contains(combined, "Plan Diff Summary") {
		t.Fatalf("expected Plan Diff Summary, got:\n%s", combined)
	}
	planDiff, _, ok := strings.Cut(combined, "Order of Operations")
	if !ok {
		t.Fatalf("expected Order of Operations section, got:\n%s", combined)
	}
	if !strings.Contains(planDiff, "Create network foundation") {
		t.Fatalf("expected network foundation in plan diff, plan diff section:\n%s", planDiff)
	}
	if !strings.Contains(planDiff, "Create Docker Hub credential") {
		t.Fatalf("expected docker hub in plan diff, plan diff section:\n%s", planDiff)
	}
	if strings.Contains(planDiff, "Create project storage bucket") {
		t.Fatalf("project storage should not appear in plan diff, plan diff section:\n%s", planDiff)
	}
	if !strings.Contains(combined, "Create project storage bucket") {
		t.Fatalf("expected project storage in order of operations, got:\n%s", combined)
	}
	if strings.Contains(combined, "Order of Operations lists") {
		t.Fatalf("partial coverage explanation should require verbose output:\n%s", combined)
	}
	verbose := h.RunWithEnv([]string{"NO_COLOR=1"}, "plan", "--verbose")
	verbose.AssertSuccess(t)
	if !strings.Contains(verbose.Output, "Order of Operations lists 3 pending steps") {
		t.Fatalf("expected partial coverage note in verbose output, got:\n%s", verbose.Output)
	}
}

func TestPlanDiff_InitialFoundationAndEdgeAreOneDeployPlan(t *testing.T) {
	h := NewTestHelper(t)
	h.InitProject("e2e-network-recovery", "us-west-2").AssertSuccess(t)
	h.Run("network", "edge", "add").AssertSuccess(t)

	out := h.RunWithEnv([]string{"NO_COLOR=1"}, "plan")
	out.AssertSuccess(t)
	foundation := strings.Index(out.Output, "Create network foundation")
	edge := strings.Index(out.Output, "Create network edge")
	if foundation < 0 || edge < 0 {
		t.Fatalf("expected foundation and edge in one plan:\n%s", out.Output)
	}
	if foundation > edge {
		t.Fatalf("foundation must precede edge:\n%s", out.Output)
	}
	if !strings.Contains(out.Output, "1/3 Create network foundation") ||
		!strings.Contains(out.Output, "3/3 Create network edge") {
		t.Fatalf("expected foundation and edge around project storage in one deploy:\n%s", out.Output)
	}
}

func extractSharedPlanDocument(out string) string {
	start := strings.Index(out, "Plan Diff Summary")
	if start < 0 {
		start = strings.Index(out, "Order of Operations")
	}
	if start < 0 {
		return ""
	}
	rest := strings.TrimSpace(out[start:])
	if i := strings.Index(rest, "\n\nStarting Deployment"); i >= 0 {
		rest = strings.TrimSpace(rest[:i])
	}
	for _, suffix := range []string{
		"\n\nRun `lvx deploy` to apply these changes",
		"\n\nRun `lvx deploy` to deploy those changes to your cloud",
	} {
		if i := strings.Index(rest, suffix); i >= 0 {
			rest = strings.TrimSpace(rest[:i])
		}
	}
	return rest
}

func TestDeployPreview_PlanDiffMatchesPlanCommand(t *testing.T) {
	h := NewTestHelper(t)
	h.InitProject("e2e-plan-diff", "us-west-2").AssertSuccess(t)
	h.Run("credentials", "add", "dockerhub", "--username", "e2e-docker").AssertSuccess(t)

	planOut := h.RunWithEnv([]string{"NO_COLOR=1"}, "plan").Output
	deployOut := h.RunDeploy("--dry-run", "--yes").Output

	planCore := extractSharedPlanDocument(planOut)
	deployCore := extractSharedPlanDocument(deployOut)
	if planCore == "" || deployCore == "" {
		t.Fatalf("missing shared plan document:\nplan=%q\ndeploy=%q", planOut, deployOut)
	}
	if planCore != deployCore {
		t.Fatalf("deploy preview plan document mismatch:\n--- plan ---\n%s\n--- deploy ---\n%s", planCore, deployCore)
	}
}
