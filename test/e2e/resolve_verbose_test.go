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
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"lvx-deploy/internal/defaults"
	idUtil "lvx-deploy/internal/id"
)

func stubHFResolveEnv(t *testing.T) (extraEnv []string) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"sha":"e2ecommit0000000000000000000000000001","usedStorage":1234,"modelId":"org/e2e-model"}`))
	}))
	t.Cleanup(srv.Close)
	return []string{
		defaults.HFRevisionAPIBaseEnv + "=" + srv.URL,
		defaults.E2EStubRegistryEnv + "=1",
		defaults.E2EStubEC2OfferingsEnv + "=1",
	}
}

func TestImageAddDerivesTextOnlyAndProtectsManagedOptions(t *testing.T) {
	h := NewTestHelper(t)
	h.InitProject("text-only", "us-west-2").AssertSuccess(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if strings.HasSuffix(r.URL.Path, "/config.json") {
			_, _ = w.Write([]byte(`{"architectures":["Qwen3_5ForConditionalGeneration"],"model_type":"qwen3_5","text_config":{"model_type":"qwen3_5_text","max_position_embeddings":16384}}`))
			return
		}
		_, _ = w.Write([]byte(`{"sha":"e2ecommit0000000000000000000000000001","pipeline_tag":"image-text-to-text"}`))
	}))
	defer server.Close()
	env := []string{defaults.HFRevisionAPIBaseEnv + "=" + server.URL, defaults.E2EStubRegistryEnv + "=1", defaults.E2EStubEC2OfferingsEnv + "=1"}
	before := h.ReadPlanFile()
	bad := h.RunWithEnv(env, "image", "add", "org/qwen", "--runtime", "vllm@v0.34.0", "--runtime-arg", "port=12345", "--yes")
	if bad.ExitCode == 0 || !strings.Contains(bad.Output, "managed") || h.ReadPlanFile() != before {
		t.Fatalf("managed port should fail without mutation: %s", bad.Output)
	}
	// Even a related local fix must not be offered for a blocked runtime.
	home := t.TempDir()
	if err := os.Mkdir(filepath.Join(home, ".lvx-deploy"), 0700); err != nil {
		t.Fatal(err)
	}
	const saved = `schema_version: 1
build_fixes:
  - repo_id: org/qwen
    revision: e2ecommit0000000000000000000000000001
    runtime: vllm
    version: v0.34.0
    digest: sha256:previous
    instance_type: g5.xlarge
    failure: mamba_cache
    inference:
      runtime_args:
        max-num-seqs: "64"
`
	if err := os.WriteFile(filepath.Join(home, ".lvx-deploy", "inference-configs.yaml"), []byte(saved), 0600); err != nil {
		t.Fatal(err)
	}
	badRuntime := h.RunWithEnv(append(env, "HOME="+home), "image", "add", "org/qwen", "--runtime", "vllm@v0.32.0", "--instance-type", "g5.xlarge", "--runtime-arg", "max-model-len=8192", "--yes")
	badRuntime.AssertNotContains(t, "Related fix").AssertContains(t, "select vllm@v0.36.0")
	if badRuntime.ExitCode == 0 || !strings.Contains(badRuntime.Output, "text-only integration") || h.ReadPlanFile() != before {
		t.Fatalf("incompatible runtime should fail without mutation: %s", badRuntime.Output)
	}
	for _, tc := range []struct {
		name    string
		version string
		args    []string
	}{
		{"omitted runtime", "v0.36.0", nil},
		{"unversioned runtime", "v0.36.0", []string{"--runtime", "vllm"}},
		{"previous default and context", "v0.34.0", []string{"--runtime", "vllm@v0.34.0", "--runtime-arg", "max-model-len=8192"}},
		{"explicit default and context", "v0.36.0", []string{"--runtime", "vllm@v0.36.0", "--runtime-arg", "max-model-len=8192"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := NewTestHelper(t)
			h.InitProject("text-only", "us-west-2").AssertSuccess(t)
			args := append([]string{"image", "add", "Qwen/Qwen3.5-4B", "-n", "my-qwen-img", "--yes"}, tc.args...)
			result := h.RunWithEnv(env, args...).AssertSuccess(t)
			const warning = "This selection is outside our current tested baseline"
			if tc.version == "v0.34.0" {
				result.AssertContains(t, warning)
			} else {
				result.AssertNotContains(t, warning)
			}
			if h.ExtractIDWithPrefix(result.Output, idUtil.ImageIDPrefix) == "" {
				t.Fatal("missing image ID")
			}
			for _, want := range []string{"tag: " + tc.version, "digest: sha256:e2e", "text_only: true", "reasoning_parser: qwen3"} {
				if !strings.Contains(h.ReadPlanFile(), want) {
					t.Fatalf("plan missing %q: %s", want, h.ReadPlanFile())
				}
			}
			planOutput := h.Run("plan").AssertSuccess(t).Output
			for _, want := range []string{"text_serving_only: true", "reasoning_parser: qwen3"} {
				if !strings.Contains(planOutput, want) {
					t.Fatalf("plan output missing %q: %s", want, planOutput)
				}
			}
			if len(tc.args) > 2 && !strings.Contains(planOutput, `max-model-len: "8192"`) {
				t.Fatalf("plan omitted context limit: %s", planOutput)
			}
		})
	}
}

func TestResolveVerboseEnv_ModelAddShowsSummaryNotRawJSON(t *testing.T) {
	h := NewTestHelper(t)
	h.InitProject("resolve-e2e", "us-west-2").AssertSuccess(t)

	env := stubHFResolveEnv(t)
	env = append(env, defaults.ResolveVerboseEnv+"=1")
	out := h.RunWithEnv(env, "model", "add", "org/e2e-model-verbose-env", "--yes").AssertSuccess(t)
	out.AssertContains(t, "Resolved model summary")
	out.AssertNotContains(t, `"modelId": "org/e2e-model"`)
}

func TestResolveVerbose_ModelAddShowsSummaryNotRawJSON(t *testing.T) {
	h := NewTestHelper(t)
	h.InitProject("resolve-e2e", "us-west-2").AssertSuccess(t)

	out := h.RunWithEnv(stubHFResolveEnv(t), "model", "add", "org/e2e-model", "-v", "--yes").AssertSuccess(t)
	out.AssertContains(t, "Resolving model org/e2e-model")
	out.AssertContains(t, "GET ")
	out.AssertContains(t, "/api/models/org/e2e-model/revision/")
	out.AssertContains(t, "Resolved model summary")
	out.AssertContains(t, "Repository size:")
	out.AssertNotContains(t, `"modelId": "org/e2e-model"`)
	out.AssertNotContains(t, `"hugging_face"`)
}

func TestResolveDebug_ModelAddShowsRawJSON(t *testing.T) {
	h := NewTestHelper(t)
	h.InitProject("resolve-e2e", "us-west-2").AssertSuccess(t)

	out := h.RunWithEnv(stubHFResolveEnv(t), "model", "add", "org/e2e-model", "--debug", "--yes").AssertSuccess(t)
	out.AssertContains(t, "Resolving model org/e2e-model")
	out.AssertContains(t, `"modelId": "org/e2e-model"`)
	out.AssertContains(t, "e2ecommit0000000000000000000000000001")
	out.AssertNotContains(t, "Resolved model summary")
}

func TestResolveDebugEnv_ModelAddShowsRawJSON(t *testing.T) {
	h := NewTestHelper(t)
	h.InitProject("resolve-e2e", "us-west-2").AssertSuccess(t)

	env := stubHFResolveEnv(t)
	env = append(env, defaults.ResolveDebugEnv+"=1")
	out := h.RunWithEnv(env, "model", "add", "org/e2e-model-env", "--yes").AssertSuccess(t)
	out.AssertContains(t, `"modelId": "org/e2e-model"`)
	out.AssertNotContains(t, "Resolved model summary")
}

func TestResolveVerbose_ImageAddShowsRequestLinesNotRuntimeJSON(t *testing.T) {
	h := NewTestHelper(t)
	h.InitProject("resolve-e2e", "us-west-2").AssertSuccess(t)

	out := h.RunWithEnv(stubHFResolveEnv(t), "image", "add", "org/e2e-model", "--runtime", "vllm", "-v", "--yes").AssertSuccess(t)
	out.AssertContains(t, "Resolving model org/e2e-model")
	out.AssertContains(t, "Resolving runtime vllm@v0.36.0")
	out.AssertContains(t, "HEAD ")
	out.AssertContains(t, "/v2/vllm/vllm-openai/manifests/")
	out.AssertContains(t, "catalog: vllm →")
	out.AssertContains(t, "Resolved runtime summary")
	out.AssertContains(t, "Type:")
	out.AssertNotContains(t, `"catalog_tagged_uri"`)
	out.AssertNotContains(t, `"type": "vllm"`)
}

func TestResolveDebug_ImageAddShowsRuntimeJSON(t *testing.T) {
	h := NewTestHelper(t)
	h.InitProject("resolve-e2e", "us-west-2").AssertSuccess(t)

	out := h.RunWithEnv(stubHFResolveEnv(t), "image", "add", "org/e2e-model", "--runtime", "vllm", "--debug", "--yes").AssertSuccess(t)
	out.AssertContains(t, "Resolving runtime vllm@v0.36.0")
	out.AssertContains(t, "digest: sha256:")
	out.AssertContains(t, `"full_size"`)
	out.AssertNotContains(t, `"upstream"`)
	out.AssertNotContains(t, `"catalog_tagged_uri"`)
}

func TestResolveVerbose_ModelEditShowsSummaryNotRawJSON(t *testing.T) {
	h := NewTestHelper(t)
	h.InitProject("resolve-e2e", "us-west-2").AssertSuccess(t)
	env := stubHFResolveEnv(t)

	add := h.RunWithEnv(env, "model", "add", "org/e2e-model", "--yes").AssertSuccess(t)
	modelID := h.ExtractIDWithPrefix(add.Output, idUtil.ModelIDPrefix)
	if modelID == "" {
		t.Fatal("missing model id")
	}

	out := h.RunWithEnv(env, "model", "edit", modelID, "-r", "org/e2e-model-v2", "-v").AssertSuccess(t)
	out.AssertContains(t, "Resolving model org/e2e-model-v2")
	out.AssertContains(t, "Resolved model summary")
	out.AssertNotContains(t, `"modelId": "org/e2e-model"`)
}

func TestResolveDebug_ModelEditShowsRawJSON(t *testing.T) {
	h := NewTestHelper(t)
	h.InitProject("resolve-e2e", "us-west-2").AssertSuccess(t)
	env := stubHFResolveEnv(t)

	add := h.RunWithEnv(env, "model", "add", "org/e2e-model", "--yes").AssertSuccess(t)
	modelID := h.ExtractIDWithPrefix(add.Output, idUtil.ModelIDPrefix)
	if modelID == "" {
		t.Fatal("missing model id")
	}

	out := h.RunWithEnv(env, "model", "edit", modelID, "-r", "org/e2e-model-v2", "--debug").AssertSuccess(t)
	out.AssertContains(t, "Resolving model org/e2e-model-v2")
	out.AssertContains(t, `"modelId": "org/e2e-model"`)
}

func TestResolveVerbose_ImageEditRuntimeShowsURLsNotJSON(t *testing.T) {
	h := NewTestHelper(t)
	h.InitProject("resolve-e2e", "us-west-2").AssertSuccess(t)
	env := stubHFResolveEnv(t)

	h.RunWithEnv(env, "model", "add", "org/e2e-model", "--yes").AssertSuccess(t)
	add := h.RunWithEnv(env, "image", "add", "org/e2e-model", "--runtime", "vllm", "--yes").AssertSuccess(t)
	imageID := h.ExtractIDWithPrefix(add.Output, idUtil.ImageIDPrefix)
	if imageID == "" {
		t.Fatal("missing image id")
	}

	out := h.RunWithEnv(env, "image", "edit", imageID, "--runtime", "vllm:v0.9.0", "-v").AssertSuccess(t)
	out.AssertContains(t, "Resolving runtime vllm@v0.9.0")
	out.AssertContains(t, "Resolved runtime summary")
	out.AssertNotContains(t, `"catalog_ref": "vllm:v0.9.0"`)
}

func TestResolveDebug_ImageEditRuntimeShowsJSON(t *testing.T) {
	h := NewTestHelper(t)
	h.InitProject("resolve-e2e", "us-west-2").AssertSuccess(t)
	env := stubHFResolveEnv(t)

	h.RunWithEnv(env, "model", "add", "org/e2e-model", "--yes").AssertSuccess(t)
	add := h.RunWithEnv(env, "image", "add", "org/e2e-model", "--runtime", "vllm", "--yes").AssertSuccess(t)
	imageID := h.ExtractIDWithPrefix(add.Output, idUtil.ImageIDPrefix)
	if imageID == "" {
		t.Fatal("missing image id")
	}

	out := h.RunWithEnv(env, "image", "edit", imageID, "--runtime", "vllm:v0.9.0", "--debug").AssertSuccess(t)
	out.AssertContains(t, "Resolving runtime vllm@v0.9.0")
	out.AssertContains(t, "HEAD ")
	out.AssertNotContains(t, `"catalog_ref"`)
}

func TestRuntimeLatest_AddAndEditPinConcreteVersion(t *testing.T) {
	h := NewTestHelper(t)
	h.InitProject("runtime-latest", "us-west-2").AssertSuccess(t)
	env := stubHFPipelineEnv(t, "text-generation")
	add := h.RunWithEnv(env, "image", "add", "org/model", "--runtime", "vllm@latest", "--yes").AssertSuccess(t)
	add.AssertContains(t, "Resolving runtime vllm@latest")
	add.AssertContains(t, "Selected vllm@v0.9.0 from latest stable")
	add.AssertContains(t, "This selection is outside our current tested baseline")
	add.AssertNotContains(t, `"tag_name"`)
	imageID := h.ExtractIDWithPrefix(add.Output, idUtil.ImageIDPrefix)
	if imageID == "" {
		t.Fatal("missing image id")
	}
	for _, want := range []string{"tag: v0.9.0", "digest: sha256:e2e", "upstream_image_ref: docker.io/vllm/vllm-openai@sha256:e2e"} {
		if !strings.Contains(h.ReadPlanFile(), want) {
			t.Fatalf("plan missing %q:\n%s", want, h.ReadPlanFile())
		}
	}
	edit := h.RunWithEnv(env, "image", "edit", imageID, "--runtime", "vllm:latest", "-v").AssertSuccess(t)
	edit.AssertContains(t, "api.github.com/repos/vllm-project/vllm/releases/latest")
	edit.AssertContains(t, "/manifests/v0.9.0")
	edit.AssertNotContains(t, "/manifests/latest")
	edit.AssertContains(t, "Selected vllm@v0.9.0 from latest stable")
	debug := h.RunWithEnv(env, "image", "edit", imageID, "--runtime", "vllm@latest", "--debug").AssertSuccess(t)
	debug.AssertContains(t, `"tag_name": "v0.9.0"`)
	debug.AssertContains(t, "/manifests/v0.9.0")
}

func TestImageContextLimitAddEditAndReset(t *testing.T) {
	h := NewTestHelper(t)
	h.InitProject("image-context", "us-west-2").AssertSuccess(t)
	env := stubHFPipelineEnv(t, "text-generation")
	add := h.RunWithEnv(env, "image", "add", "org/model", "--runtime-arg", "max-model-len=8192", "--yes").AssertSuccess(t)
	imageID := h.ExtractIDWithPrefix(add.Output, idUtil.ImageIDPrefix)
	if imageID == "" || strings.Count(h.ReadPlanFile(), `max-model-len: "8192"`) != 2 {
		t.Fatalf("context must be stored in intent and resolved snapshot: %s", h.ReadPlanFile())
	}
	h.RunWithEnv(env, "image", "edit", imageID, "--runtime-arg", "max-model-len=4096").AssertSuccess(t)
	if strings.Count(h.ReadPlanFile(), `max-model-len: "4096"`) != 2 {
		t.Fatalf("edited context missing from plan: %s", h.ReadPlanFile())
	}
	h.RunWithEnv(env, "image", "edit", imageID, "--remove-runtime-arg", "max-model-len").AssertSuccess(t)
	if strings.Contains(h.ReadPlanFile(), "max-model-len:") {
		t.Fatalf("reset context still present: %s", h.ReadPlanFile())
	}
}
