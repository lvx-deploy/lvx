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

package image

import (
	"testing"
	"time"

	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/plan"
)

func TestBuildFingerprint_ContentBased(t *testing.T) {
	model := plan.Model{
		Component: plan.ComponentID("mdl-other"),
		Resolved: &plan.ModelResolution{
			Source: common.ModelSource{
				Type: common.ModelSourceTypeHuggingFace,
				HuggingFace: &common.ModelSourceHuggingFace{
					Revision: "5c38ec7c405ec4b44b94cc5a9bb96e735b38267a",
				},
			},
		},
	}
	runtime := plan.RuntimeResolution{
		Digest: "sha256:28568563c4600d2c30b56ceba0ac6b4167c3b0b1d60c4c978d8c769877baa778",
	}

	got := buildFingerprint(model, runtime, "x86_64")
	want := "sha256:8c5943250cb4eb54b46bad81ca7c45fe0fa48b79017b19187293790bb8b3d9eb"
	if got != want {
		t.Fatalf("fingerprint = %q, want %q", got, want)
	}
}

func TestFingerprintIncludesRuntimeArgs(t *testing.T) {
	const base = "sha256:base"
	fingerprint := func(args common.RuntimeArgs) string {
		return fingerprintWithInference(base, plan.ImageInference{RuntimeArgs: args})
	}
	if fingerprint(nil) != base {
		t.Fatal("runtime defaults must preserve the base fingerprint")
	}
	seen := map[string]bool{base: true}
	for _, args := range []common.RuntimeArgs{
		{"max-num-seqs": "0"}, {"max-num-seqs": "128"}, {"future": "128"}, {"future": ""},
		{"future": "one two"}, {"future": "one", "two": ""},
	} {
		key := fingerprint(args)
		if seen[key] {
			t.Fatalf("runtime arguments did not change identity: %v", args)
		}
		seen[key] = true
	}
	settings := plan.ImageInference{RuntimeArgs: common.RuntimeArgs{"two": "", "future": "one"}}
	if !seen[fingerprint(settings.RuntimeArgs)] {
		t.Fatal("argument order changed the fingerprint")
	}
	parser := fingerprintWithServing(base, settings, true, "qwen3")
	if parser == fingerprint(settings.RuntimeArgs) || parser == fingerprintWithServing(base, settings, true, "gemma4") || fingerprintWithServing(base, plan.ImageInference{}, true, "") == base {
		t.Fatal("derived serving settings must participate in image identity")
	}
}

func TestBuildFingerprint_IgnoresComponentIDs(t *testing.T) {
	baseModel := plan.Model{
		Component: plan.ComponentID("mdl-a"),
		Resolved: &plan.ModelResolution{
			Source: common.ModelSource{
				Type: common.ModelSourceTypeHuggingFace,
				HuggingFace: &common.ModelSourceHuggingFace{
					Revision: "abc123",
				},
			},
		},
	}
	altModel := baseModel
	altModel.ID = "mdl-b"

	baseRuntime := plan.RuntimeResolution{
		Digest: "sha256:deadbeef",
	}

	base := buildFingerprint(baseModel, baseRuntime, "x86_64")
	if buildFingerprint(altModel, baseRuntime, "x86_64") != base {
		t.Fatal("fingerprint should not depend on model IDs")
	}
}

func TestBuildBundleName(t *testing.T) {
	model := plan.Model{Ref: "TinyLlama/TinyLlama-1.1B-Chat-v1.0"}
	runtime := plan.RuntimeResolution{
		Runtime: plan.RuntimeTypeVLLM,
		Tag:     "v0.25.0",
	}
	got := buildBundleName(model, runtime, "x86_64")
	want := "TinyLlama/TinyLlama-1.1B-Chat-v1.0/vllm@v0.25.0/x86_64"
	if got != want {
		t.Fatalf("bundle = %q, want %q", got, want)
	}
}

func TestResolveImage_EmbedsFullRuntimeSnapshot(t *testing.T) {
	resolvedAt := time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC)
	model := plan.Model{
		Ref: "org/model",
		Resolved: &plan.ModelResolution{
			Source: common.ModelSource{
				Type: common.ModelSourceTypeHuggingFace,
				HuggingFace: &common.ModelSourceHuggingFace{
					RepoID:   "org/model",
					Revision: "abc1234567890abcdef1234567890abcdef12345678",
				},
			},
		},
	}
	runtime := plan.RuntimeResolution{
		Runtime:          plan.RuntimeTypeVLLM,
		Tag:              "v0.26.0",
		Digest:           "sha256:abc123",
		UpstreamImageRef: "docker.io/vllm/vllm-openai@sha256:abc123",
		FullSizeBytes:    123,
		ResolvedAt:       resolvedAt,
	}

	got, err := resolveImage(model, runtime, "g5.xlarge", "x86_64", plan.ImageAcceleratorNVIDIA)
	if err != nil {
		t.Fatalf("resolveImage: %v", err)
	}
	if got.Runtime.Digest != runtime.Digest {
		t.Fatalf("runtime digest = %q", got.Runtime.Digest)
	}
	if got.Runtime.UpstreamImageRef != runtime.UpstreamImageRef {
		t.Fatalf("upstream ref = %q", got.Runtime.UpstreamImageRef)
	}
	if got.Runtime.FullSizeBytes != runtime.FullSizeBytes {
		t.Fatalf("full size = %d", got.Runtime.FullSizeBytes)
	}
	if !got.Runtime.ResolvedAt.Equal(resolvedAt) {
		t.Fatalf("resolved_at = %v", got.Runtime.ResolvedAt)
	}
}
