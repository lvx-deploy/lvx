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

package clioutput

import (
	"bytes"
	"testing"
	"time"

	"lvx-deploy/internal/domain/registry"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/plan"
)

func TestResolveVerboseOutput_Golden(t *testing.T) {
	var buf bytes.Buffer
	cp := NewTestConsolePresenter(&buf, &bytes.Buffer{})
	cp.DisableColors()

	ctx := WithResolveVerbose(WithPresenter(t.Context(), cp), true)

	fixed := time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC)

	PrintResolvingModel(ctx, "org/golden-model")
	PrintResolvedModelDetail(ctx, "https://huggingface.co/api/models/org/golden-model/revision/main", []byte(`{"sha":"abc123","usedStorage":99,"modelId":"org/golden-model"}`))
	PrintResolvedModelSummary(ctx, plan.ModelResolution{
		Source: common.ModelSource{
			Type: common.ModelSourceTypeHuggingFace,
			HuggingFace: &common.ModelSourceHuggingFace{
				UsedStorageBytes: 99,
			},
		},
	})

	PrintResolvingRuntime(ctx, "vllm")
	runtimeResolved := plan.RuntimeResolution{
		Runtime:          plan.RuntimeTypeVLLM,
		Tag:              "v0.36.0",
		UpstreamImageRef: "docker.io/vllm/vllm-openai@sha256:abc",
		Digest:           "sha256:abc",
		FullSizeBytes:    100,
		ResolvedAt:       fixed,
	}
	PrintResolvedRuntimeDetail(ctx, []string{
		"HEAD https://index.docker.io/v2/vllm/vllm-openai/manifests/v0.36.0",
		"GET https://hub.docker.com/v2/repositories/vllm/vllm-openai/tags/v0.36.0/",
	}, nil)
	PrintResolvedRuntimeSummary(ctx, runtimeResolved, RuntimeResolveSummaryInput{
		CatalogRef:       "vllm",
		CatalogTaggedURI: "docker.io/vllm/vllm-openai:v0.36.0",
		RegistryTag:      "v0.36.0",
	})

	AssertGolden(t, "resolve_verbose_sample", buf.String())
}

func TestResolveDebugOutput_Golden(t *testing.T) {
	var buf bytes.Buffer
	cp := NewTestConsolePresenter(&buf, &bytes.Buffer{})
	cp.DisableColors()

	ctx := WithResolveDebug(WithPresenter(t.Context(), cp), true)

	PrintResolvingModel(ctx, "org/golden-model")
	PrintResolvedModelDetail(ctx, "https://huggingface.co/api/models/org/golden-model/revision/main", []byte(`{"sha":"abc123","usedStorage":99,"modelId":"org/golden-model"}`))

	PrintResolvingRuntime(ctx, "vllm")
	PrintResolvedRuntimeDetail(ctx, nil, []registry.WireExchange{
		{
			RequestLine: "HEAD https://index.docker.io/v2/vllm/vllm-openai/manifests/v0.36.0",
			Body:        []byte("digest: sha256:abc\n"),
		},
		{
			RequestLine: "GET https://hub.docker.com/v2/repositories/vllm/vllm-openai/tags/v0.36.0/",
			Body:        []byte(`{"name":"v0.36.0","full_size":100,"digest":"sha256:abc"}`),
		},
	})

	AssertGolden(t, "resolve_debug_sample", buf.String())
}
