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
	"strings"
	"testing"
	"time"

	"lvx-deploy/internal/types/plan"
)

func TestPrintResolvedRuntimeSummary_OmitsWhenNotVerbose(t *testing.T) {
	var buf bytes.Buffer
	cp := NewTestConsolePresenter(&buf, &bytes.Buffer{})
	ctx := WithPresenter(t.Context(), cp)

	PrintResolvedRuntimeSummary(ctx, vllmLikeRuntimeResolution(), vllmLikeRuntimeTrace())
	if buf.Len() != 0 {
		t.Fatalf("expected no output, got:\n%s", buf.String())
	}
}

func TestPrintResolvedRuntimeSummary_FullMetadata(t *testing.T) {
	var buf bytes.Buffer
	cp := NewTestConsolePresenter(&buf, &bytes.Buffer{})
	cp.DisableColors()
	ctx := WithResolveVerbose(WithPresenter(t.Context(), cp), true)

	PrintResolvedRuntimeSummary(ctx, vllmLikeRuntimeResolution(), vllmLikeRuntimeTrace())

	got := buf.String()
	for _, want := range []string{
		"catalog: vllm → docker.io/vllm/vllm-openai:latest",
		"Resolved runtime summary",
		"Type:",
		"vllm",
		"Tag:",
		"v0.9.0",
		"Digest:",
		"sha256:abc",
		"Upstream image:",
		"docker.io/vllm/vllm-openai@sha256:abc",
		"Image size:",
		"100 B",
		"Registry tag:",
		"latest",
		"GitHub release:",
		"v0.9.0",
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("missing %q in:\n%s", want, got)
		}
	}
}

func TestPrintResolvedRuntimeSummary_OmitsEmptyResolution(t *testing.T) {
	lines := resolvedRuntimeSummaryLines(plan.RuntimeResolution{}, RuntimeResolveSummaryInput{})
	if len(lines) != 0 {
		t.Fatalf("lines = %v", lines)
	}
}

func vllmLikeRuntimeResolution() plan.RuntimeResolution {
	return plan.RuntimeResolution{
		Runtime:          plan.RuntimeTypeVLLM,
		Tag:              "v0.9.0",
		UpstreamImageRef: "docker.io/vllm/vllm-openai@sha256:abc",
		Digest:           "sha256:abc",
		FullSizeBytes:    100,
		ResolvedAt:       time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC),
	}
}

func vllmLikeRuntimeTrace() RuntimeResolveSummaryInput {
	return RuntimeResolveSummaryInput{
		CatalogRef:       "vllm",
		CatalogTaggedURI: "docker.io/vllm/vllm-openai:latest",
		RegistryTag:      "latest",
		GitHubLatestTag:  "v0.9.0",
	}
}
