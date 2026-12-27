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

	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/plan"
)

func TestPrintResolvedModelSummary_OmitsWhenNotVerbose(t *testing.T) {
	var buf bytes.Buffer
	cp := NewTestConsolePresenter(&buf, &bytes.Buffer{})
	ctx := WithPresenter(t.Context(), cp)

	PrintResolvedModelSummary(ctx, wanLikeModelResolution())
	if buf.Len() != 0 {
		t.Fatalf("expected no output, got:\n%s", buf.String())
	}
}

func TestPrintResolvedModelSummary_FullMetadata(t *testing.T) {
	var buf bytes.Buffer
	cp := NewTestConsolePresenter(&buf, &bytes.Buffer{})
	cp.DisableColors()
	ctx := WithResolveVerbose(WithPresenter(t.Context(), cp), true)

	PrintResolvedModelSummary(ctx, wanLikeModelResolution())

	got := buf.String()
	for _, want := range []string{
		"Resolved model summary",
		"Repository size:",
		"42.3 GiB",
		"Parameters:",
		"1.419B",
		"Parameter dtype:",
		"F32",
		"Estimated weight size:",
		"5.3 GiB",
		"Pipeline:",
		"text-to-video",
		"Library:",
		"diffusers",
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("missing %q in:\n%s", want, got)
		}
	}
}

func TestPrintResolvedModelSummary_PartialRepositoryOnly(t *testing.T) {
	lines := resolvedModelSummaryLines(&common.ModelSourceHuggingFace{UsedStorageBytes: 99})
	if len(lines) != 1 || !strings.Contains(lines[0], "Repository size:") {
		t.Fatalf("lines = %v", lines)
	}
}

func TestPrintResolvedModelSummary_EmptyReturnsNoLines(t *testing.T) {
	if lines := resolvedModelSummaryLines(&common.ModelSourceHuggingFace{}); len(lines) != 0 {
		t.Fatalf("lines = %v", lines)
	}
}

func TestFormatParameterDtypes_MixedSorted(t *testing.T) {
	got := formatParameterDtypes(map[string]int64{"F32": 1, "I64": 2})
	if got != "F32, I64" {
		t.Fatalf("got %q", got)
	}
}

func wanLikeModelResolution() plan.ModelResolution {
	const params = int64(1_418_996_800)
	return plan.ModelResolution{
		Source: common.ModelSource{
			Type: common.ModelSourceTypeHuggingFace,
			HuggingFace: &common.ModelSourceHuggingFace{
				UsedStorageBytes:             45408720136,
				SafetensorsParameterTotal:    params,
				SafetensorsParametersByDtype: map[string]int64{"F32": params},
				EstimatedWeightBytes:         params * 4,
				PipelineTag:                  "text-to-video",
				LibraryName:                  "diffusers",
			},
		},
	}
}
