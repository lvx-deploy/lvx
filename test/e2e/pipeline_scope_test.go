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

func stubHFPipelineEnv(t *testing.T, pipelineTag string) []string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		pipeline := ""
		if pipelineTag != "" {
			pipeline = fmt.Sprintf(`,"pipeline_tag":%q`, pipelineTag)
		}
		_, _ = fmt.Fprintf(w, `{"sha":"e2ecommit0000000000000000000000000001","usedStorage":1234,"modelId":"org/e2e-model"%s}`, pipeline)
	}))
	t.Cleanup(srv.Close)
	return []string{
		defaults.HFRevisionAPIBaseEnv + "=" + srv.URL,
		defaults.E2EStubRegistryEnv + "=1",
		defaults.E2EStubEC2OfferingsEnv + "=1",
	}
}

func TestPipelineScope_ModelWarningFollowsResultAndPrecedesHints(t *testing.T) {
	h := NewTestHelper(t)
	h.InitProject("pipeline-scope", "us-west-2").AssertSuccess(t)
	env := stubHFPipelineEnv(t, "text-to-video")
	added := h.RunWithEnv(env, "model", "add", "org/video", "--yes").AssertSuccess(t)
	assertModelWarningOrder(t, added.Output, "New model added")
	id := h.ExtractIDWithPrefix(added.Output, "mdl")
	if id == "" {
		t.Fatal("missing model ID")
	}
	edited := h.RunWithEnv(env, "model", "edit", id, "--ref", "org/video-v2", "--yes").AssertSuccess(t)
	assertModelWarningOrder(t, edited.Output, "edited in lvx-plan.yaml")
	metadata := h.RunWithEnv(env, "model", "edit", id, "--desc", "updated", "--yes").AssertSuccess(t)
	metadata.AssertNotContains(t, "This model uses a non-text-generation pipeline")
}

func assertModelWarningOrder(t *testing.T, text, result string) {
	t.Helper()
	resultAt := strings.Index(text, result)
	warningAt := strings.Index(text, "<!> This model uses a non-text-generation pipeline and cannot be used to create an inference image. Choose a text-generation model.")
	hintAt := strings.Index(text, "Run `lvx plan`")
	if resultAt < 0 || warningAt <= resultAt || hintAt <= warningAt || strings.Count(text, "This model uses a non-text-generation pipeline") != 1 {
		t.Fatalf("expected result, one warning, then command hints:\n%s", text)
	}
}

func TestPipelineScope_MissingMetadataRequiresExplicitRuntime(t *testing.T) {
	h := NewTestHelper(t)
	h.InitProject("pipeline-scope", "us-west-2").AssertSuccess(t)
	before := h.ReadPlanFile()

	out := h.RunWithEnv(stubHFPipelineEnv(t, ""), "image", "add", "org/private", "--yes")
	out.AssertFailed(t)
	out.AssertContains(t, "no Hugging Face pipeline metadata")
	out.AssertContains(t, "lvx image add org/private --runtime vllm")
	out.AssertNotContains(t, "Resolving runtime")
	if after := h.ReadPlanFile(); after != before {
		t.Fatalf("missing-metadata rejection mutated plan:\n%s", after)
	}
}

func TestPipelineScope_MissingMetadataExplicitRuntimeWarnsOnce(t *testing.T) {
	h := NewTestHelper(t)
	h.InitProject("pipeline-scope", "us-west-2").AssertSuccess(t)

	out := h.RunWithEnv(stubHFPipelineEnv(t, ""),
		"image", "add", "org/private", "--runtime", "vllm", "--yes").AssertSuccess(t)
	if got := strings.Count(out.Output, "Confirm that it is a text-generation model compatible with vLLM"); got != 1 {
		t.Fatalf("unverified notice count = %d, want 1:\n%s", got, out.Output)
	}
	if !strings.Contains(h.ReadPlanFile(), "org/private") {
		t.Fatalf("explicit unverified image missing from plan:\n%s", h.ReadPlanFile())
	}
}

func TestPipelineScope_TextGenerationAllowsDefaultRuntime(t *testing.T) {
	h := NewTestHelper(t)
	h.InitProject("pipeline-scope", "us-west-2").AssertSuccess(t)

	out := h.RunWithEnv(stubHFPipelineEnv(t, "text-generation"),
		"image", "add", "org/text", "--yes").AssertSuccess(t)
	out.AssertNotContains(t, "Confirm that it is a text-generation model compatible with vLLM")
	if !strings.Contains(h.ReadPlanFile(), "org/text") {
		t.Fatalf("text-generation image missing from plan:\n%s", h.ReadPlanFile())
	}
}

func TestPipelineScope_ImageEditRejectsKnownNonTextWithoutPlanMutation(t *testing.T) {
	h := NewTestHelper(t)
	h.InitProject("pipeline-scope", "us-west-2").AssertSuccess(t)
	add := h.RunWithEnv(stubHFPipelineEnv(t, "text-generation"),
		"image", "add", "org/text", "--yes").AssertSuccess(t)
	imageID := h.ExtractIDWithPrefix(add.Output, "img")
	if imageID == "" {
		t.Fatal("missing image id")
	}
	before := h.ReadPlanFile()

	out := h.RunWithEnv(stubHFPipelineEnv(t, "text-to-video"),
		"image", "edit", imageID, "--model", "org/video", "--runtime", "vllm", "--yes")
	out.AssertFailed(t)
	out.AssertContains(t, "pipeline text-to-video")
	out.AssertNotContains(t, "Resolving runtime")
	if after := h.ReadPlanFile(); after != before {
		t.Fatalf("pipeline rejection mutated image edit:\n%s", after)
	}
}

func TestPipelineScope_ImageEditMissingMetadataRequiresExplicitRuntime(t *testing.T) {
	h := NewTestHelper(t)
	h.InitProject("pipeline-scope", "us-west-2").AssertSuccess(t)
	env := stubHFPipelineEnv(t, "")
	add := h.RunWithEnv(env,
		"image", "add", "org/private", "--runtime", "vllm", "--yes").AssertSuccess(t)
	imageID := h.ExtractIDWithPrefix(add.Output, "img")
	if imageID == "" {
		t.Fatal("missing image id")
	}
	before := h.ReadPlanFile()

	rejected := h.RunWithEnv(env,
		"image", "edit", imageID, "--model", "org/private-v2", "--yes")
	rejected.AssertFailed(t)
	rejected.AssertContains(t, "no Hugging Face pipeline metadata")
	rejected.AssertContains(t, "--model org/private-v2 --runtime vllm")
	rejected.AssertNotContains(t, "Resolving runtime")
	if after := h.ReadPlanFile(); after != before {
		t.Fatalf("missing-metadata rejection mutated image edit:\n%s", after)
	}

	accepted := h.RunWithEnv(env,
		"image", "edit", imageID, "--model", "org/private-v2", "--runtime", "vllm", "--yes").AssertSuccess(t)
	if got := strings.Count(accepted.Output, "Confirm that it is a text-generation model compatible with vLLM"); got != 1 {
		t.Fatalf("unverified notice count = %d, want 1:\n%s", got, accepted.Output)
	}
}
