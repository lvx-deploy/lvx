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

	"lvx-deploy/internal/domain/registry"
)

func TestPrintFetchingRegionAvailability_RoutesToActivityNote(t *testing.T) {
	var buf bytes.Buffer
	cp := NewTestConsolePresenter(&buf, &bytes.Buffer{})
	cp.DisableColors()
	var noted []string
	ctx := ContextWithAvailabilityActivity(WithPresenter(t.Context(), cp), func(line string) {
		noted = append(noted, line)
	})

	PrintFetchingRegionAvailability(ctx, "us-west-1")
	if buf.Len() != 0 {
		t.Fatalf("wrote %q before the compact page", buf.String())
	}
	if len(noted) != 1 || noted[0] != FetchingEC2AvailabilityLine("us-west-1") {
		t.Fatalf("noted %#v", noted)
	}
}

func TestPrintFetchingRegionAvailability(t *testing.T) {
	var buf bytes.Buffer
	cp := NewTestConsolePresenter(&buf, &bytes.Buffer{})
	cp.DisableColors()
	ctx := WithPresenter(t.Context(), cp)

	PrintFetchingRegionAvailability(ctx, " us-west-1 ")
	if got := buf.String(); got != "Fetching EC2 availability for us-west-1"+ProgressEllipsis+"\n" {
		t.Fatalf("got %q", got)
	}

	buf.Reset()
	PrintFetchingRegionAvailability(ctx, "  ")
	if buf.Len() != 0 {
		t.Fatalf("empty region wrote %q", buf.String())
	}
}

func TestResolveVerbose_DefaultOff(t *testing.T) {
	if ResolveVerbose(t.Context()) {
		t.Fatal("expected resolve verbose off by default")
	}
}

func TestResolveDebug_DefaultOff(t *testing.T) {
	if ResolveDebug(t.Context()) {
		t.Fatal("expected resolve debug off by default")
	}
}

func TestResolveVerboseAndDebug_Independent(t *testing.T) {
	ctx := WithResolveDebug(t.Context(), true)
	if ResolveVerbose(ctx) {
		t.Fatal("debug alone must not enable verbose")
	}
	if !ResolveDebug(ctx) {
		t.Fatal("expected debug on")
	}

	ctx = WithResolveVerbose(t.Context(), true)
	if !ResolveVerbose(ctx) {
		t.Fatal("expected verbose on")
	}
	if ResolveDebug(ctx) {
		t.Fatal("verbose alone must not enable debug")
	}
}

func TestPrintResolvedModelDetail_OmitsWithoutResolveFlags(t *testing.T) {
	var buf bytes.Buffer
	cp := NewTestConsolePresenter(&buf, &bytes.Buffer{})
	ctx := WithPresenter(t.Context(), cp)

	PrintResolvedModelDetail(ctx, "https://example.com/x", []byte(`{"sha":"abc"}`))
	if buf.Len() != 0 {
		t.Fatalf("expected no output, got:\n%s", buf.String())
	}
}

func TestPrintResolvedModelDetail_VerboseShowsGETNotJSON(t *testing.T) {
	var buf bytes.Buffer
	cp := NewTestConsolePresenter(&buf, &bytes.Buffer{})
	cp.DisableColors()
	ctx := WithResolveVerbose(WithPresenter(t.Context(), cp), true)

	const getURL = "https://huggingface.co/api/models/org/model/revision/main"
	PrintResolvedModelDetail(ctx, getURL, []byte(`{"sha":"deadbeef","usedStorage":42,"modelId":"org/model"}`))

	got := buf.String()
	if !strings.Contains(got, "GET "+getURL) {
		t.Fatalf("expected GET URL, got:\n%s", got)
	}
	if strings.Contains(got, "deadbeef") {
		t.Fatalf("verbose must not print raw JSON, got:\n%s", got)
	}
}

func TestPrintResolvedModelDetail_DebugShowsGETAndJSON(t *testing.T) {
	var buf bytes.Buffer
	cp := NewTestConsolePresenter(&buf, &bytes.Buffer{})
	cp.DisableColors()
	ctx := WithResolveDebug(WithPresenter(t.Context(), cp), true)

	const getURL = "https://huggingface.co/api/models/org/model/revision/main"
	PrintResolvedModelDetail(ctx, getURL, []byte(`{"sha":"deadbeef","usedStorage":42,"modelId":"org/model"}`))

	got := buf.String()
	if !strings.Contains(got, "GET "+getURL) {
		t.Fatalf("expected GET URL, got:\n%s", got)
	}
	if !strings.Contains(got, "  \"sha\": \"deadbeef\"") {
		t.Fatalf("expected raw HF field, got:\n%s", got)
	}
}

func TestPrintResolvedRuntimeDetail_VerboseShowsURLsNotJSON(t *testing.T) {
	var buf bytes.Buffer
	cp := NewTestConsolePresenter(&buf, &bytes.Buffer{})
	cp.DisableColors()
	ctx := WithResolveVerbose(WithPresenter(t.Context(), cp), true)

	runtimeURLs := []string{
		"HEAD https://index.docker.io/v2/vllm/vllm-openai/manifests/latest",
		"GET https://hub.docker.com/v2/repositories/vllm/vllm-openai/tags/latest/",
	}
	PrintResolvedRuntimeDetail(ctx, runtimeURLs, nil)

	got := buf.String()
	if !strings.Contains(got, runtimeURLs[0]) {
		t.Fatalf("expected HEAD line, got:\n%s", got)
	}
	if strings.Contains(got, `"catalog_tagged_uri"`) {
		t.Fatalf("verbose must not print runtime JSON, got:\n%s", got)
	}
}

func TestPrintResolvedRuntimeDetail_DebugShowsPerHopBodies(t *testing.T) {
	var buf bytes.Buffer
	cp := NewTestConsolePresenter(&buf, &bytes.Buffer{})
	cp.DisableColors()
	ctx := WithResolveDebug(WithPresenter(t.Context(), cp), true)

	PrintResolvedRuntimeDetail(ctx, nil, []registry.WireExchange{
		{RequestLine: "HEAD https://example.com/manifests/latest", Body: []byte("digest: sha256:dead\n")},
		{RequestLine: "GET https://hub.docker.com/v2/repositories/x/tags/latest/", Body: []byte(`{"full_size":99}`)},
	})

	got := buf.String()
	if !strings.Contains(got, "digest: sha256:dead") {
		t.Fatalf("expected HEAD body, got:\n%s", got)
	}
	if !strings.Contains(got, `"full_size": 99`) {
		t.Fatalf("expected GET JSON body, got:\n%s", got)
	}
	if strings.Contains(got, `"upstream"`) {
		t.Fatalf("must not print merged resolve blob, got:\n%s", got)
	}
}
