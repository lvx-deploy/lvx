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

package catalog

import (
	"slices"
	"strings"
	"testing"
)

func TestRuntimeCatalogV01Discovery(t *testing.T) {
	if got := RuntimeNames(); !slices.Equal(got, []string{"vllm"}) {
		t.Fatalf("RuntimeNames() = %v", got)
	}
	if !IsCatalogRuntime("vllm") {
		t.Fatal("expected vllm in catalog")
	}
	if IsCatalogRuntime("vllm-omni") {
		t.Fatal("vllm-omni must not be discoverable in v0.1")
	}
	if _, ok := RuntimePlan("vllm-omni"); ok {
		t.Fatal("vllm-omni must not have a runtime plan")
	}
}

func TestResolveRuntimeImageRejectsVLLMOmni(t *testing.T) {
	if _, err := ResolveRuntimeImage("vllm-omni", "v0.21.0"); err == nil {
		t.Fatal("expected vllm-omni resolution to fail")
	}
}

func TestVLLMQualifiedDefault(t *testing.T) {
	const wantTag = "v0.34.0"
	if got, ok := RuntimeDefaultTag("vllm"); !ok || got != wantTag {
		t.Fatalf("RuntimeDefaultTag(vllm) = %q, %v; want %q, true", got, ok, wantTag)
	}

	for _, requested := range []string{""} {
		t.Run("requested_"+requested, func(t *testing.T) {
			tag, err := ResolveRuntimeTag("vllm", requested)
			if err != nil {
				t.Fatal(err)
			}
			if tag != wantTag {
				t.Fatalf("ResolveRuntimeTag(vllm, %q) = %q, want %q", requested, tag, wantTag)
			}
			image, err := ResolveRuntimeImage("vllm", requested)
			if err != nil {
				t.Fatal(err)
			}
			if !strings.HasSuffix(image, ":"+wantTag) {
				t.Fatalf("ResolveRuntimeImage(vllm, %q) = %q", requested, image)
			}
		})
	}
}

func TestVLLMRejectsFloatingVersionAlias(t *testing.T) {
	if _, err := ResolveRuntimeTag("vllm", "latest"); err == nil {
		t.Fatal("expected an explicit version or the qualified default")
	}
}

func TestResolveRuntimeTagKeepsExplicitNonDefault(t *testing.T) {
	tag, err := ResolveRuntimeTag("vllm", "0.31.0")
	if err != nil {
		t.Fatal(err)
	}
	if tag != "v0.31.0" {
		t.Fatalf("tag = %q, want v0.31.0", tag)
	}
}

func TestRuntimeContainerStartCommand(t *testing.T) {
	args, err := RuntimeContainerStartCommand("vllm", "/opt/lvx/model", 8000)
	if err != nil {
		t.Fatalf("vllm: %v", err)
	}
	if !slices.Equal(args, []string{"/opt/lvx/model"}) {
		t.Fatalf("vllm start = %v", args)
	}
	if _, err := RuntimeContainerStartCommand("vllm-omni", "/opt/lvx/model", 8000); err == nil {
		t.Fatal("expected vllm-omni start command lookup to fail")
	}
}
