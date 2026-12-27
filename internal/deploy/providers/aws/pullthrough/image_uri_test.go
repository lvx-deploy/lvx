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

package pullthrough

import (
	"testing"

	"lvx-deploy/internal/types/plan"
)

func TestCachedImageURIFromResolution(t *testing.T) {
	t.Parallel()

	rt := plan.ImageRuntimeSnapshot{
		Type:             plan.RuntimeTypeVLLM,
		Tag:              "v0.27.1",
		Digest:           "sha256:abc",
		UpstreamImageRef: "docker.io/vllm/vllm-openai",
	}
	registry := "111122223333.dkr.ecr.us-west-2.amazonaws.com"

	projectID := "prj-test1234"
	got, err := CachedImageURIFromResolution(registry, projectID, rt)
	if err != nil {
		t.Fatalf("CachedImageURIFromResolution: %v", err)
	}
	want := registry + "/lvx-deploy/" + projectID + "/rt/vllm/vllm-openai@sha256:abc"
	if got != want {
		t.Fatalf("URI = %q, want %q", got, want)
	}
}

func TestCachedImageURIFromResolutionRequiresDigest(t *testing.T) {
	t.Parallel()

	_, err := CachedImageURIFromResolution("111122223333.dkr.ecr.us-west-2.amazonaws.com", "prj-test", plan.ImageRuntimeSnapshot{
		UpstreamImageRef: "docker.io/vllm/vllm-openai",
		Tag:              "v0.27.1",
	})
	if err == nil {
		t.Fatal("expected error when digest is missing")
	}
}

func TestECRRepositoryFromUpstream(t *testing.T) {
	t.Parallel()

	projectID := "prj-test1234"
	got := ECRRepositoryFromUpstream(projectID, "docker.io/vllm/vllm-openai:v0.27.1")
	want := "lvx-deploy/" + projectID + "/rt/vllm/vllm-openai"
	if got != want {
		t.Fatalf("repo = %q, want %q", got, want)
	}
}
