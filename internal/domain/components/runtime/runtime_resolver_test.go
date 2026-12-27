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

package runtime

import (
	"errors"
	"lvx-deploy/internal/domain/registry"
	"strings"
	"testing"

	"lvx-deploy/internal/defaults"
	"lvx-deploy/internal/types/plan"
)

func TestResolveFromRefDetail_CaptureWireOrder(t *testing.T) {
	t.Setenv(defaults.E2EStubRegistryEnv, "1")
	t.Cleanup(func() { t.Setenv(defaults.E2EStubRegistryEnv, "") })

	resolved, trace, err := ResolveFromRefDetail("vllm", true)
	if err != nil {
		t.Fatal(err)
	}
	if len(trace.WireExchanges) < 2 {
		t.Fatalf("wire = %+v", trace.WireExchanges)
	}
	if !strings.HasPrefix(trace.WireExchanges[0].RequestLine, "HEAD ") {
		t.Fatalf("first hop = %q", trace.WireExchanges[0].RequestLine)
	}
	if !strings.HasPrefix(trace.WireExchanges[1].RequestLine, "GET ") {
		t.Fatalf("second hop = %q", trace.WireExchanges[1].RequestLine)
	}
	if !strings.Contains(trace.WireExchanges[1].RequestLine, "hub.docker.com") {
		t.Fatalf("docker hop = %q", trace.WireExchanges[1].RequestLine)
	}
	for _, value := range []string{
		resolved.Tag,
		trace.CatalogTaggedURI,
		trace.RegistryTag,
		trace.WireExchanges[0].RequestLine,
		trace.WireExchanges[1].RequestLine,
	} {
		if !strings.Contains(value, "v0.34.0") {
			t.Fatalf("default resolve value %q does not contain qualified tag", value)
		}
		if strings.Contains(value, "latest") {
			t.Fatalf("default resolve value still follows latest: %q", value)
		}
	}
	if trace.GitHubLatestTag != "" {
		t.Fatalf("pinned default unexpectedly queried GitHub latest: %+v", trace)
	}
}

func TestResolveFromRefDetail_NoWireWhenCaptureOff(t *testing.T) {
	t.Setenv(defaults.E2EStubRegistryEnv, "1")
	t.Cleanup(func() { t.Setenv(defaults.E2EStubRegistryEnv, "") })

	res, trace, err := ResolveFromRefDetail("vllm", false)
	if err != nil {
		t.Fatal(err)
	}
	if res.Runtime != plan.RuntimeTypeVLLM {
		t.Fatalf("runtime = %q", res.Runtime)
	}
	if res.Tag != "v0.34.0" {
		t.Fatalf("tag = %q, want v0.34.0", res.Tag)
	}
	if res.Digest == "" || !strings.Contains(res.UpstreamImageRef, "@"+res.Digest) {
		t.Fatalf("runtime is not digest-pinned: %+v", res)
	}
	if len(trace.WireExchanges) != 0 {
		t.Fatalf("wire = %+v", trace.WireExchanges)
	}
}

func TestResolveLatestPinsConcreteRelease(t *testing.T) {
	t.Setenv(defaults.E2EStubRegistryEnv, "1")
	resolved, trace, err := ResolveFromRefDetail("vllm:latest", true)
	if err != nil {
		t.Fatal(err)
	}
	if resolved.Tag != "v0.9.0" || resolved.Digest == "" || !strings.HasSuffix(resolved.UpstreamImageRef, "@"+resolved.Digest) {
		t.Fatalf("resolution = %+v", resolved)
	}
	if trace.CatalogRef != "vllm:latest" || trace.GitHubLatestTag != resolved.Tag || !strings.HasSuffix(trace.CatalogTaggedURI, ":v0.9.0") {
		t.Fatalf("trace = %+v", trace)
	}
	if len(trace.WireExchanges) != 3 || len(trace.RequestURLs) != 3 {
		t.Fatalf("trace = %+v", trace)
	}
	for i, want := range []string{"GET https://api.github.com/", "HEAD https://index.docker.io/v2/vllm/vllm-openai/manifests/v0.9.0", "GET https://hub.docker.com/v2/repositories/vllm/vllm-openai/tags/v0.9.0/"} {
		if !strings.HasPrefix(trace.RequestURLs[i], want) || trace.WireExchanges[i].RequestLine != trace.RequestURLs[i] {
			t.Fatalf("hop %d = %+v", i, trace)
		}
	}
	_, quiet, err := ResolveFromRefDetail("vllm:latest", false)
	if err != nil || len(quiet.WireExchanges) != 0 {
		t.Fatalf("quiet trace = %+v, %v", quiet, err)
	}
}

func TestLatestResolutionFailuresDoNotFallBack(t *testing.T) {
	for _, failAt := range []string{"release", "digest"} {
		t.Run(failAt, func(t *testing.T) {
			var calls []string
			deps := runtimeResolvers{
				latest: func(_ string, _ *registry.WireCapture) (string, error) {
					calls = append(calls, "release")
					if failAt == "release" {
						return "", errors.New("release unavailable")
					}
					return "v1.2.3", nil
				},
				digest: func(ref string, _ *registry.WireCapture) (string, error) {
					calls = append(calls, ref)
					return "", errors.New("manifest unavailable")
				},
				tagAndSize: func(_ string, _ string, _ *registry.WireCapture) registry.TagAndSize {
					t.Fatal("unexpected metadata lookup")
					return registry.TagAndSize{}
				},
			}
			_, _, err := resolveFromRefDetail("vllm:latest", false, deps)
			if err == nil {
				t.Fatal("expected error")
			}
			if failAt == "release" && len(calls) != 1 {
				t.Fatalf("calls = %v", calls)
			}
			if failAt == "digest" && (len(calls) != 2 || calls[1] != "docker.io/vllm/vllm-openai:v1.2.3") {
				t.Fatalf("calls = %v", calls)
			}
		})
	}
}
