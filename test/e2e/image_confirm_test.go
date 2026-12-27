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
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"lvx-deploy/internal/defaults"
)

const e2eLargeRepoUsedStorage = 60 * 1024 * 1024 * 1024 // 60 GiB - large download + hard oversize on g5.xlarge

func stubHFLargeRepoEnv(t *testing.T) []string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		body := fmt.Sprintf(
			`{"sha":"e2ecommit0000000000000000000000000001","usedStorage":%d,"modelId":"org/e2e-large-repo"}`,
			e2eLargeRepoUsedStorage,
		)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	return []string{
		defaults.HFRevisionAPIBaseEnv + "=" + srv.URL,
		defaults.E2EStubRegistryEnv + "=1",
		defaults.E2EStubEC2OfferingsEnv + "=1",
	}
}

func TestImageAddConfirm_DeclineLeavesPlanEmpty(t *testing.T) {
	h := NewTestHelper(t)
	h.InitProject("confirm-e2e", "us-west-2").AssertSuccess(t)

	env := stubHFLargeRepoEnv(t)
	out := h.RunWithStdinEnv(env, "n\n",
		"image", "add", "org/e2e-large-repo", "--runtime", "vllm", "--instance-type", "g5.xlarge",
	).AssertSuccess(t)

	out.AssertContains(t, "Continue with adding this image to the plan?")
	out.AssertContains(t, "Operation cancelled")
	plan := h.ReadPlanFile()
	if strings.Contains(plan, "org/e2e-large-repo") {
		t.Fatalf("expected no image in plan after decline:\n%s", plan)
	}
}

func TestImageAddConfirm_AcceptWritesPlan(t *testing.T) {
	h := NewTestHelper(t)
	h.InitProject("confirm-e2e", "us-west-2").AssertSuccess(t)

	env := stubHFLargeRepoEnv(t)
	out := h.RunWithStdinEnv(env, "y\n",
		"image", "add", "org/e2e-large-repo", "--runtime", "vllm", "--instance-type", "g5.xlarge",
	).AssertSuccess(t)

	out.AssertContains(t, "Continue with adding this image to the plan?")
	out.AssertNotContains(t, "Operation cancelled")
	if id := h.ExtractIDWithPrefix(out.Output, "img"); id == "" {
		t.Fatal("missing image id after accept")
	}
	plan := h.ReadPlanFile()
	if !strings.Contains(plan, "org/e2e-large-repo") {
		t.Fatalf("expected image in plan after accept:\n%s", plan)
	}
}

func seedLargeRepoImage(t *testing.T, h *TestHelper, env []string) (imgID string) {
	t.Helper()
	modelOut := h.RunWithEnv(env, "model", "add", "org/e2e-large-repo", "--yes").AssertSuccess(t)
	mdlID := h.ExtractIDWithPrefix(modelOut.Output, "mdl")
	if mdlID == "" {
		t.Fatal("missing model id from model add")
	}
	addOut := h.RunWithStdinEnv(env, "y\n",
		"image", "add", mdlID, "--runtime", "vllm", "--instance-type", "g6.xlarge",
	).AssertSuccess(t)
	imgID = h.ExtractIDWithPrefix(addOut.Output, "img")
	if imgID == "" {
		t.Fatal("missing image id from image add")
	}
	return imgID
}

func TestImageEditConfirm_DeclineKeepsInstanceType(t *testing.T) {
	h := NewTestHelper(t)
	h.InitProject("confirm-e2e", "us-west-2").AssertSuccess(t)

	env := stubHFLargeRepoEnv(t)
	imgID := seedLargeRepoImage(t, h, env)
	editOut := h.RunWithStdinEnv(env, "n\n", "image", "edit", imgID, "--instance-type", "g5.xlarge").AssertSuccess(t)
	editOut.AssertContains(t, "Continue with updating this image in the plan?")
	editOut.AssertContains(t, "Operation cancelled")

	plan := h.ReadPlanFile()
	if !strings.Contains(plan, "instance_type: g6.xlarge") {
		t.Fatalf("expected instance_type unchanged after decline:\n%s", plan)
	}
	if strings.Contains(plan, "instance_type: g5.xlarge\n") {
		t.Fatalf("expected g5.xlarge not written after decline:\n%s", plan)
	}
}

func TestImageEditConfirm_AcceptUpdatesInstanceType(t *testing.T) {
	h := NewTestHelper(t)
	h.InitProject("confirm-e2e", "us-west-2").AssertSuccess(t)

	env := stubHFLargeRepoEnv(t)
	imgID := seedLargeRepoImage(t, h, env)

	editOut := h.RunWithStdinEnv(env, "yes\n", "image", "edit", imgID, "--instance-type", "g5.xlarge").AssertSuccess(t)
	editOut.AssertContains(t, "Continue with updating this image in the plan?")
	editOut.AssertNotContains(t, "Operation cancelled")

	plan := h.ReadPlanFile()
	if !strings.Contains(plan, "instance_type: g5.xlarge") {
		t.Fatalf("expected instance_type g5.xlarge after accept:\n%s", plan)
	}
}
