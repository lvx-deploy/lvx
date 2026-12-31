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
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"lvx-deploy/internal/defaults"
	"lvx-deploy/internal/types/plan"
)

func TestRuntimeScope_ImageAddRejectsOmniWithoutPlanMutation(t *testing.T) {
	h := NewTestHelper(t)
	h.InitProject("runtime-scope", "us-west-2").AssertSuccess(t)
	before := h.ReadPlanFile()

	out := h.Run("image", "add", "org/model", "--runtime", "vllm-omni@v0.21.0")
	out.AssertFailed(t)
	out.AssertContains(t, "Supported runtimes: vllm")
	if after := h.ReadPlanFile(); after != before {
		t.Fatalf("rejected image add mutated plan:\n%s", after)
	}
}

func TestRuntimeScope_ImageEditRejectsOmniWithoutPlanMutation(t *testing.T) {
	h := NewTestHelper(t)
	h.InitProject("runtime-scope", "us-west-2").AssertSuccess(t)
	h.injectImageIntoPlan(t, "img-unsupported1", "bundle", "")
	before := h.ReadPlanFile()

	out := h.Run("image", "edit", "bundle", "--runtime", "vllm-omni")
	out.AssertFailed(t)
	out.AssertContains(t, "Supported runtimes: vllm")
	if after := h.ReadPlanFile(); after != before {
		t.Fatalf("rejected image edit mutated plan:\n%s", after)
	}
}

func TestRuntimeScope_OmittedVersionUsesQualifiedDefault(t *testing.T) {
	h := NewTestHelper(t)
	h.InitProject("runtime-default", "us-west-2").AssertSuccess(t)

	out := h.RunWithEnv(stubHFPipelineEnv(t, "text-generation"),
		"image", "add", "org/model", "--yes").AssertSuccess(t)
	out.AssertContains(t, "Resolving runtime vllm@v0.36.0")
	out.AssertNotContains(t, "Runtime Version Selected")
	planBody := h.ReadPlanFile()
	for _, want := range []string{"tag: v0.36.0", "digest: sha256:e2e"} {
		if !strings.Contains(planBody, want) {
			t.Fatalf("plan missing %q:\n%s", want, planBody)
		}
	}
}

func TestRuntimeScope_DefaultChangePreservesPinnedImage(t *testing.T) {
	h := NewTestHelper(t)
	h.InitProject("runtime-pins", "us-west-2").AssertSuccess(t)
	env := stubHFPipelineEnv(t, "text-generation")
	h.RunWithEnv(env, "image", "add", "org/old", "--name", "old", "--runtime", "vllm@v0.34.0", "--yes").
		AssertSuccess(t).AssertContains(t, "The recommended default is v0.36.0")
	// Use a distinct digest so re-resolving the old image against the stub would be visible.
	const previousDigest = "sha256:20fdb089454afbb324efa4110a2c025ff7b27cc1a086e07aa580b18df8ad1ce1"
	const stubDigest = "sha256:e2e0000000000000000000000000000000000000000000000000000000000001"
	h.replacePlanText(t, "digest: "+stubDigest, "digest: "+previousDigest)
	h.replacePlanText(t, "@"+stubDigest, "@"+previousDigest)
	h.RunWithEnv(env, "image", "add", "org/new", "--name", "new", "--yes").AssertSuccess(t)
	h.Run("plan").AssertSuccess(t)
	var p plan.Project
	if err := yaml.Unmarshal([]byte(h.ReadPlanFile()), &p); err != nil || len(p.Images) != 2 {
		t.Fatalf("expected both images: %v", err)
	}
	for _, img := range p.Images {
		tag, digest := "v0.36.0", stubDigest
		if img.Name == "old" {
			tag, digest = "v0.34.0", previousDigest
		}
		if img.Resolved == nil || img.Resolved.Runtime.Tag != tag || img.Resolved.Runtime.Digest != digest || !strings.HasSuffix(img.Resolved.Runtime.UpstreamImageRef, "@"+digest) {
			t.Fatalf("unexpected runtime pin for %s: %+v", img.Name, img.Resolved)
		}
	}
}

func TestRuntimeScope_ExplicitNonDefaultIsUnverified(t *testing.T) {
	h := NewTestHelper(t)
	h.InitProject("runtime-non-default", "us-west-2").AssertSuccess(t)

	out := h.RunWithEnv(stubHFPipelineEnv(t, "text-generation"),
		"image", "add", "org/model", "--runtime", "vllm@v0.32.0", "--yes").AssertSuccess(t)
	out.AssertContains(t, "v0.32.0. The recommended default is v0.36.0")
	out.AssertContains(t, "This selection is outside our current tested baseline")
	if got := strings.Count(out.Output, "This selection is outside our current tested baseline"); got != 1 {
		t.Fatalf("runtime-version notice count = %d, want 1:\n%s", got, out.Output)
	}
	if planBody := h.ReadPlanFile(); !strings.Contains(planBody, "tag: v0.32.0") {
		t.Fatalf("plan missing explicit runtime tag:\n%s", planBody)
	}
}

func TestRuntimeScope_ImageHelpNamesQualifiedDefault(t *testing.T) {
	h := NewTestHelper(t)
	out := h.Run("image", "add", "--help").AssertSuccess(t)
	out.AssertContains(t, "default: vllm@v0.36.0")
	out.AssertContains(t, "vllm@latest for latest stable")
}

func TestRuntimeScope_DeployRejectsOmniStateDrivenRetry(t *testing.T) {
	h := NewTestHelper(t)
	h.InitProject("runtime-scope", "us-west-2").AssertSuccess(t)
	h.injectImageIntoPlan(t, "img-unsupported1", "unsupported", "")
	h.replacePlanText(t, "    name: unsupported\n    on_deploy: CREATE\n", "    name: unsupported\n")
	h.replacePlanText(t, "type: vllm", "type: vllm-omni")
	projectID := h.ExtractProjectIDFromPlan()
	h.writeRuntimeScopeImageState(t, projectID, "img-unsupported1", "ERROR")

	out := h.RunDeploy("--dry-run", "--yes")
	out.AssertFailed(t)
	out.AssertContains(t, "runtime vllm-omni")
	out.AssertContains(t, "lvx image delete img-unsupported1 --cascade")
}

func TestRuntimeScope_SettledOmniStateDoesNotBlockSupportedBuild(t *testing.T) {
	h := NewTestHelper(t)
	h.InitProject("runtime-scope", "us-west-2").AssertSuccess(t)
	h.injectImageIntoPlan(t, "img-unsupported1", "unsupported", "")
	h.replacePlanText(t, "    name: unsupported\n    on_deploy: CREATE\n", "    name: unsupported\n")
	h.replacePlanText(t, "type: vllm", "type: vllm-omni")
	h.injectImageIntoPlan(t, "img-support1", "supported", "")
	projectID := h.ExtractProjectIDFromPlan()
	h.writeRuntimeScopeImageState(t, projectID, "img-unsupported1", "READY")

	out := h.RunDeploy("--dry-run", "--yes")
	out.AssertSuccess(t)
	out.AssertContains(t, "Build image supported (img-support1)")
	out.AssertNotContains(t, "Unsupported Runtime")
	out.AssertNotContains(t, "runtime vllm-omni")
}

func TestRuntimeScope_DeleteOnlyUnsupportedPlanBypassesPolicy(t *testing.T) {
	h := NewTestHelper(t)
	h.InitProject("runtime-scope", "us-west-2").AssertSuccess(t)
	h.injectImageIntoPlan(t, "img-unsupported1", "unsupported", "")
	h.replacePlanText(t, "    name: unsupported\n    on_deploy: CREATE\n", "    name: unsupported\n    on_deploy: DELETE\n")
	h.replacePlanText(t, "type: vllm", "type: vllm-omni")
	projectID := h.ExtractProjectIDFromPlan()
	h.writeRuntimeScopeImageState(t, projectID, "img-unsupported1", "READY")

	planOut := h.Run("plan")
	planOut.AssertSuccess(t)
	planOut.AssertContains(t, "Delete image unsupported (img-unsupported1)")
	planOut.AssertNotContains(t, "which LVX Deploy cannot deploy")

	deployOut := h.RunDeploy("--dry-run", "--yes")
	deployOut.AssertSuccess(t)
	deployOut.AssertContains(t, "Delete image unsupported (img-unsupported1)")
	deployOut.AssertNotContains(t, "which LVX Deploy cannot deploy")
}

func (h *TestHelper) replacePlanText(t *testing.T, old, replacement string) {
	t.Helper()
	path := filepath.Join(h.tempDir, defaults.PlanFileName)
	body, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	updated := strings.Replace(string(body), old, replacement, 1)
	if updated == string(body) {
		t.Fatalf("plan text %q not found:\n%s", old, body)
	}
	if err := os.WriteFile(path, []byte(updated), 0o644); err != nil {
		t.Fatal(err)
	}
}

func (h *TestHelper) writeRuntimeScopeImageState(t *testing.T, projectID, imageID, status string) {
	t.Helper()
	path := filepath.Join(h.tempDir, defaults.StateFileName)
	body := fmt.Sprintf(`id: %s
images:
  - id: %s
    status: %s
    build:
      destination:
        fingerprint: sha256:e2etest
meta:
  created_at: "2026-01-01T00:00:00Z"
`, projectID, imageID, status)
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}
