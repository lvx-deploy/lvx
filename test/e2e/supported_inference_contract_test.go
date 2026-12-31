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

	"lvx-deploy/internal/defaults"
)

func TestV01SupportedInferenceContract(t *testing.T) {
	t.Run("supported image service endpoint key lifecycle", testSupportedInferenceLifecycle)
	t.Run("known unsupported pipeline rejected before provider work", testUnsupportedPipelineContract)
	t.Run("hand edited Omni and multi GPU rejected before provider work", testHandEditedUnsupportedContract)
	t.Run("unsupported cleanup remains available", testUnsupportedCleanupContract)
	t.Run("image build failure exits nonzero without success footer", testImageBuildFailureContract)
}

func testSupportedInferenceLifecycle(t *testing.T) {
	h := NewTestHelper(t)
	h.InitProject("supported-contract", "us-west-2").AssertSuccess(t)
	h.Run("credentials", "add", "dockerhub", "--username", "e2e-docker").AssertSuccess(t)
	h.Run("network", "edge", "add").AssertSuccess(t)
	prepareReadyNetworkContract(t, h)
	env := stubHFPipelineEnv(t, "text-generation")

	imageOut := h.RunWithEnv(env, "image", "add", "org/model", "--yes").AssertSuccess(t)
	imageID := h.ExtractIDWithPrefix(imageOut.Output, "img")
	if imageID == "" {
		t.Fatalf("image ID missing:\n%s", imageOut.Output)
	}
	serviceOut := h.Run("service", "add", imageID, "--name", "api", "--yes").AssertSuccess(t)
	serviceID := h.ExtractIDWithPrefix(serviceOut.Output, "srv")
	if serviceID == "" {
		t.Fatalf("service ID missing:\n%s", serviceOut.Output)
	}
	edgeOut := h.Run("endpoint", "add", serviceID, "--name", "chat", "--with-key=team", "--yes").AssertSuccess(t)
	endpointID := h.ExtractIDWithPrefix(edgeOut.Output, "ept")
	keyID := h.ExtractIDWithPrefix(edgeOut.Output, "key")
	if endpointID == "" || keyID == "" {
		t.Fatalf("endpoint/key IDs missing:\n%s", edgeOut.Output)
	}

	planOut := h.Run("plan").AssertSuccess(t)
	assertOrderedOutput(t, planOut.Output,
		"Build image",
		"Create service",
		"Create endpoint",
		"Create key",
	)
	deployOut := h.RunWithEnv([]string{
		defaults.E2EStubAWSEnv + "=1",
		"DOCKER_HUB_TOKEN=e2e-token",
	}, "deploy", "--dry-run", "--yes").AssertSuccess(t)
	deployOut.AssertContains(t, "DRY RUN: No changes were made")

	planBody := h.ReadPlanFile()
	for _, want := range []string{
		imageID,
		serviceID,
		endpointID,
		keyID,
		"type: vllm",
		"tag: v0.36.0",
		"digest: sha256:e2e",
	} {
		if !strings.Contains(planBody, want) {
			t.Fatalf("supported plan missing %q:\n%s", want, planBody)
		}
	}

	imageHelp := h.Run("image", "--help").AssertSuccess(t)
	imageHelp.AssertContains(t, "--runtime selects the vLLM version for your model")
	addHelp := h.Run("image", "add", "--help").AssertSuccess(t)
	addHelp.AssertContains(t, "default: vllm@v0.36.0")
	assertNoObsoleteInferenceGuidance(t, imageOut.Output+planOut.Output+deployOut.Output+imageHelp.Output+addHelp.Output)
}

func testUnsupportedPipelineContract(t *testing.T) {
	h := NewTestHelper(t)
	h.InitProject("pipeline-contract", "us-west-2").AssertSuccess(t)
	before := h.ReadPlanFile()

	out := h.RunWithEnv(stubHFPipelineEnv(t, "text-to-video"),
		"image", "add", "org/video", "--runtime", "vllm", "--yes")
	out.AssertFailed(t)
	out.AssertContains(t, "pipeline text-to-video")
	out.AssertContains(t, "inference images require text-generation")
	out.AssertNotContains(t, "Resolving runtime")
	assertNoProviderMutationOutput(t, out.Output)
	if after := h.ReadPlanFile(); after != before {
		t.Fatalf("pipeline rejection mutated plan:\n%s", after)
	}
}

func testHandEditedUnsupportedContract(t *testing.T) {
	t.Run("Omni", func(t *testing.T) {
		h := NewTestHelper(t)
		h.InitProject("omni-contract", "us-west-2").AssertSuccess(t)
		h.injectImageIntoPlan(t, "img-unsupported1", "unsupported", "")
		h.replacePlanText(t, "type: vllm", "type: vllm-omni")
		before := h.ReadPlanFile()

		out := h.RunDeploy("--dry-run", "--yes")
		out.AssertFailed(t)
		out.AssertContains(t, "runtime vllm-omni")
		out.AssertContains(t, "which LVX Deploy cannot deploy")
		out.AssertContains(t, "lvx image delete img-unsupported1 --cascade")
		out.AssertNotContains(t, "lvx-state.yaml")
		assertNoProviderMutationOutput(t, out.Output)
		if after := h.ReadPlanFile(); after != before {
			t.Fatalf("Omni rejection mutated plan:\n%s", after)
		}
	})

	t.Run("multi GPU", func(t *testing.T) {
		h := NewTestHelper(t)
		h.InitProject("multi-gpu-contract", "us-west-2").AssertSuccess(t)
		h.injectImageIntoPlan(t, "img-multi001", "multi", "")
		h.replacePlanText(t, "        count: 1\n", "        count: 4\n")
		before := h.ReadPlanFile()

		out := h.RunDeploy("--dry-run", "--yes")
		out.AssertFailed(t)
		out.AssertContains(t, "4 image-build GPUs")
		out.AssertContains(t, "lvx image edit img-multi001 --instance-type g5.xlarge")
		assertNoProviderMutationOutput(t, out.Output)
		if after := h.ReadPlanFile(); after != before {
			t.Fatalf("multi-GPU rejection mutated plan:\n%s", after)
		}
	})
}

func testUnsupportedCleanupContract(t *testing.T) {
	h := NewTestHelper(t)
	h.InitProject("unsupported-cleanup-contract", "us-west-2").AssertSuccess(t)
	h.injectImageIntoPlan(t, "img-unsupported1", "unsupported", "")
	h.replacePlanText(t, "type: vllm", "type: vllm-omni")
	h.writeRuntimeScopeImageState(t, h.ExtractProjectIDFromPlan(), "img-unsupported1", "READY")

	h.Run("image", "delete", "unsupported", "--cascade", "--yes").AssertSuccess(t)
	planOut := h.Run("plan").AssertSuccess(t)
	planOut.AssertContains(t, "Delete image unsupported (img-unsupported1)")
	planOut.AssertNotContains(t, "which LVX Deploy cannot deploy")
	deployOut := h.RunDeploy("--dry-run", "--yes").AssertSuccess(t)
	deployOut.AssertContains(t, "Delete image unsupported (img-unsupported1)")
	deployOut.AssertNotContains(t, "which LVX Deploy cannot deploy")
}

func testImageBuildFailureContract(t *testing.T) {
	h := NewTestHelper(t)
	h.InitProject("build-failure-contract", "us-west-2").AssertSuccess(t)
	h.writeInFlightImageBuild(t, h.ExtractProjectIDFromPlan())
	h.replacePlanText(t, "    enabled: false\n    cidr: 10.77.0.0/16", "    enabled: true\n    cidr: 10.77.0.0/16")

	out := h.RunWithEnv([]string{
		defaults.E2EStubAWSEnv + "=1",
		defaults.E2EStubImageBuildFailureEnv + "=1",
	}, "deploy", "--yes")
	out.AssertFailed(t)
	out.AssertContains(t, "Image build failed")
	out.AssertContains(t, "inference container exited with code 1")
	out.AssertNotContains(t, "Image build complete")
	out.AssertNotContains(t, "Deployment complete")
}

func assertOrderedOutput(t *testing.T, output string, values ...string) {
	t.Helper()
	previous := -1
	for _, value := range values {
		index := strings.Index(output, value)
		if index < 0 {
			t.Fatalf("output missing %q:\n%s", value, output)
		}
		if index <= previous {
			t.Fatalf("%q is out of order:\n%s", value, output)
		}
		previous = index
	}
}

func prepareReadyNetworkContract(t *testing.T, h *TestHelper) {
	t.Helper()
	h.replacePlanText(t,
		"  foundation:\n    on_deploy: CREATE\n    enabled: true",
		"  foundation:\n    enabled: true",
	)
	h.replacePlanText(t,
		"  edge:\n    on_deploy: CREATE\n    enabled: true",
		"  edge:\n    enabled: true",
	)

	projectID := h.ExtractProjectIDFromPlan()
	stateBody := fmt.Sprintf(`id: %s
provider:
  aws:
    account_id: "111122223333"
    automation_role_arn: arn:aws:iam::111122223333:role/LvxDeployAutomationRole-%s
network:
  status: READY
meta:
  created_at: "2026-01-01T00:00:00Z"
`, projectID, projectID)
	statePath := filepath.Join(h.tempDir, defaults.StateFileName)
	if err := os.WriteFile(statePath, []byte(stateBody), 0644); err != nil {
		t.Fatalf("prepare ready network contract: %v", err)
	}
}

func assertNoProviderMutationOutput(t *testing.T, output string) {
	t.Helper()
	for _, forbidden := range []string{
		"Credential Resolution",
		"Starting Deployment",
		"Launching ephemeral build worker",
		"Creating VPC",
	} {
		if strings.Contains(output, forbidden) {
			t.Fatalf("unsupported plan reached provider mutation %q:\n%s", forbidden, output)
		}
	}
}

func assertNoObsoleteInferenceGuidance(t *testing.T, output string) {
	t.Helper()
	for _, forbidden := range []string{
		"vllm-omni",
		"--tensor-parallel-size",
		"try --runtime",
		"neither runtime",
	} {
		if strings.Contains(strings.ToLower(output), strings.ToLower(forbidden)) {
			t.Fatalf("supported output contains obsolete guidance %q:\n%s", forbidden, output)
		}
	}
}
