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

package plan

import (
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"lvx-deploy/internal/types/common"
)

func TestImageDisplaySummary(t *testing.T) {
	img := Image{
		InstanceType: "g5.xlarge",
		Resolved: &ImageResolution{
			Model: ImageModelSnapshot{
				Source: common.ModelSource{
					Type: common.ModelSourceTypeHuggingFace,
					HuggingFace: &common.ModelSourceHuggingFace{
						RepoID: "BAAI/bge-small-en-v1.5",
					},
				},
				Ref: "BAAI/bge-small-en-v1.5",
			},
			Runtime: ImageRuntimeSnapshot{
				Type: RuntimeTypeVLLM,
				Tag:  "v0.24.0",
			},
			Architecture: "x86_64",
			Fingerprint:  "sha256:abc",
		},
	}

	got := ImageDisplaySummary(img)
	want := "BAAI/bge-small-en-v1.5 / vllm@v0.24.0 / x86_64"
	if got != want {
		t.Fatalf("summary = %q, want %q", got, want)
	}
}

func TestImageResolutionGPUYAMLOrder(t *testing.T) {
	raw, err := yaml.Marshal(Image{
		InstanceType: "g4dn.xlarge",
		Resolved: &ImageResolution{
			Runtime:      ImageRuntimeSnapshot{Type: RuntimeTypeVLLM, Tag: "v0.32.0"},
			GPU:          &ImageGPU{InstanceType: "g4dn.xlarge", Model: "T4", Count: 1, MemoryMiB: 16384, VCPU: 4},
			Architecture: "x86_64",
			BundleName:   "model/vllm@v0.32.0/x86_64",
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	runtime := strings.Index(text, "runtime:")
	gpu := strings.Index(text, "gpu:")
	bundle := strings.Index(text, "bundle_name:")
	if runtime < 0 || gpu < runtime || bundle < gpu {
		t.Fatalf("yaml =\n%s", text)
	}
	if strings.Contains(text, "\ngpu:") {
		t.Fatalf("gpu is a top-level image field:\n%s", text)
	}
	block := text[gpu:]
	typeAt := strings.Index(block, "instance_type:")
	modelAt := strings.Index(block, "model:")
	if typeAt < 0 || modelAt < typeAt {
		t.Fatalf("gpu instance_type order:\n%s", text)
	}
}
