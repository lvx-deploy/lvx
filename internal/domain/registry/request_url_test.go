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

package registry

import "testing"

func TestManifestHEADRequestURL_DockerHub(t *testing.T) {
	got, ok := ManifestHEADRequestURL("docker.io/vllm/vllm-openai:latest")
	if !ok {
		t.Fatal("expected ok")
	}
	want := "https://index.docker.io/v2/vllm/vllm-openai/manifests/latest"
	if got != want {
		t.Fatalf("got %q want %q", got, want)
	}
}

func TestDockerHubTagRequestURL(t *testing.T) {
	got := DockerHubTagRequestURL("docker.io/vllm/vllm-openai:latest", "latest")
	want := "https://hub.docker.com/v2/repositories/vllm/vllm-openai/tags/latest/"
	if got != want {
		t.Fatalf("got %q want %q", got, want)
	}
}

func TestGitHubLatestReleaseRequestURL(t *testing.T) {
	got := GitHubLatestReleaseRequestURL("vllm-project/vllm")
	if got != "https://api.github.com/repos/vllm-project/vllm/releases/latest" {
		t.Fatalf("got %q", got)
	}
}
