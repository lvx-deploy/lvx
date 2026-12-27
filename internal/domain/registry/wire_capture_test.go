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

import (
	"strings"
	"testing"

	"lvx-deploy/internal/defaults"
)

func TestResolveDigest_E2EStubRecordsHEAD(t *testing.T) {
	t.Setenv(defaults.E2EStubRegistryEnv, "1")
	t.Cleanup(func() { t.Setenv(defaults.E2EStubRegistryEnv, "") })

	cap := NewWireCapture()
	_, err := ResolveDigest("docker.io/vllm/vllm-openai:latest", cap)
	if err != nil {
		t.Fatal(err)
	}
	ex := cap.Exchanges()
	if len(ex) != 1 {
		t.Fatalf("exchanges = %d", len(ex))
	}
	if !strings.HasPrefix(ex[0].RequestLine, "HEAD ") {
		t.Fatalf("request = %q", ex[0].RequestLine)
	}
	if !strings.Contains(string(ex[0].Body), "digest: "+e2eStubDigest) {
		t.Fatalf("body = %q", ex[0].Body)
	}
}

func TestResolveTagAndSize_E2EStubRecordsGET(t *testing.T) {
	t.Setenv(defaults.E2EStubRegistryEnv, "1")
	t.Cleanup(func() { t.Setenv(defaults.E2EStubRegistryEnv, "") })

	cap := NewWireCapture()
	ts := ResolveTagAndSize("docker.io/vllm/vllm-openai:latest", "", cap)
	if ts.FullSizeBytes != 1 {
		t.Fatalf("size = %d", ts.FullSizeBytes)
	}
	ex := cap.Exchanges()
	if len(ex) != 1 || !strings.HasPrefix(ex[0].RequestLine, "GET ") {
		t.Fatalf("exchanges = %+v", ex)
	}
	if !strings.Contains(string(ex[0].Body), `"full_size"`) {
		t.Fatalf("body = %s", ex[0].Body)
	}
}

func TestResolveLatestGitHubReleaseTag_E2EStubRecordsGET(t *testing.T) {
	t.Setenv(defaults.E2EStubRegistryEnv, "1")
	t.Cleanup(func() { t.Setenv(defaults.E2EStubRegistryEnv, "") })

	cap := NewWireCapture()
	tag, err := ResolveLatestGitHubReleaseTag("vllm-project/vllm", cap)
	if err != nil {
		t.Fatal(err)
	}
	if tag != "v0.9.0" {
		t.Fatalf("tag = %q", tag)
	}
	ex := cap.Exchanges()
	if len(ex) != 1 || !strings.Contains(ex[0].RequestLine, "api.github.com") {
		t.Fatalf("exchanges = %+v", ex)
	}
	if !strings.Contains(string(ex[0].Body), `"tag_name"`) {
		t.Fatalf("body = %s", ex[0].Body)
	}
}
