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

package inferencepolicy

import (
	"lvx-deploy/internal/types/common"
	"testing"
)

func TestTextOnlyIntegrationIsSpecificToArchitectureTaskAndRuntime(t *testing.T) {
	for _, tc := range []struct{ arch, model, text, tag, parser string }{
		{"Qwen3_5ForConditionalGeneration", "qwen3_5", "qwen3_5_text", "image-text-to-text", "qwen3"},
		{"Mistral3ForConditionalGeneration", "mistral3", "ministral3", "", ""},
		{"Gemma4ForConditionalGeneration", "gemma4", "gemma4_text", "any-to-any", "gemma4"},
	} {
		source := common.ModelSource{HuggingFace: &common.ModelSourceHuggingFace{PipelineTag: tc.tag, Config: &common.HFModelConfig{Architectures: []string{tc.arch}, ModelType: tc.model, TextModelType: tc.text}}}
		if !KnownMultimodal(source) {
			t.Fatalf("unrecognized architecture %s", tc.arch)
		}
		for _, tag := range []string{"v0.34.0", "v0.36.0"} {
			if !TextOnlyIntegration(source, "vllm", tag) {
				t.Fatalf("missing integration for %s on %s", tc.arch, tag)
			}
			if got := ReasoningParser(source, "vllm", tag); got != tc.parser {
				t.Fatalf("parser for %s on %s = %q, want %q", tc.arch, tag, got, tc.parser)
			}
		}
		for _, tag := range []string{"v0.32.0", "v0.35.0", "v0.36.1", "latest"} {
			if TextOnlyIntegration(source, "vllm", tag) || ReasoningParser(source, "vllm", tag) != "" {
				t.Fatalf("unverified runtime %s inherited settings for %s", tag, tc.arch)
			}
		}
		source.HuggingFace.PipelineTag = "text-to-video"
		for _, tag := range []string{"v0.34.0", "v0.36.0"} {
			if TextOnlyIntegration(source, "vllm", tag) || ReasoningParser(source, "vllm", tag) != "" {
				t.Fatalf("incompatible task accepted for %s on %s", tc.arch, tag)
			}
		}
	}
}
