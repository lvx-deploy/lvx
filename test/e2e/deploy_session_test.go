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

func TestDeploySession_BlockedWhenNewEdgeIntentDuringImageBuild(t *testing.T) {
	h := NewTestHelper(t)
	h.InitProject("e2e", "us-west-2").AssertSuccess(t)
	projectID := h.ExtractProjectIDFromPlan()
	h.writeInFlightImageBuild(t, projectID)
	h.enableNetworkEdgeCreate(t)

	out := h.Run("deploy", "--yes")
	out.AssertFailed(t)
	out.AssertContains(t, "Deployment already in progress")
	out.AssertContains(t, "Image build:")
	out.AssertContains(t, "`--yes` does not bypass this guard")
	out.AssertNotContains(t, "Credential Resolution")
	out.AssertNotContains(t, "Resuming In-flight Deployment Watch")
}

func TestDeploySession_ResumeSkipsPlanAndConfirm(t *testing.T) {
	h := NewTestHelper(t)
	h.InitProject("e2e", "us-west-2").AssertSuccess(t)
	projectID := h.ExtractProjectIDFromPlan()
	h.writeInFlightImageBuild(t, projectID)

	out := h.RunDeploy("--dry-run")
	out.AssertContains(t, "Resuming In-flight Deployment Watch")
	out.AssertContains(t, "Image build:")
	out.AssertNotContains(t, "Order of Operations")
	out.AssertNotContains(t, "Are you sure")
}

func TestDeploySession_ApplyDryRunWithoutBootstrap(t *testing.T) {
	h := NewTestHelper(t)
	h.InitProject("e2e", "us-west-2").AssertSuccess(t)
	imageID := "img-pending1"
	h.injectImageIntoPlan(t, imageID, "bundle", "")

	out := h.RunLive("deploy", "--dry-run", "--yes")
	out.AssertSuccess(t)
	out.AssertContains(t, "Order of Operations")
	out.AssertContains(t, "Build image")
	out.AssertContains(t, "DRY RUN")
	out.AssertNotContains(t, "Credential Resolution")
	out.AssertContains(t, "no live AWS deploy audit")
}

func TestDeploySession_ApplyDryRunShowsPlan(t *testing.T) {
	h := NewTestHelper(t)
	h.InitProject("e2e", "us-west-2").AssertSuccess(t)
	projectID := h.ExtractProjectIDFromPlan()
	h.writeBootstrappedAWSState(t, projectID)
	imageID := "img-pending1"
	h.injectImageIntoPlan(t, imageID, "bundle", "")

	out := h.RunDeploy("--dry-run", "--yes")
	out.AssertContains(t, "Order of Operations")
	out.AssertContains(t, "Build image")
	out.AssertContains(t, "DRY RUN")
	out.AssertNotContains(t, "Deployment already in progress")
	out.AssertNotContains(t, "Resuming In-flight Deployment Watch")
	out.AssertNotContains(t, "no live AWS deploy audit")
}
