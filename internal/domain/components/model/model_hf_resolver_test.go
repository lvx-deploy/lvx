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

package model

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"lvx-deploy/internal/defaults"
)

func TestResolveHFModel_ReturnsRawBody(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"sha":"deadbeef","usedStorage":99,"modelId":"org/model"}`))
	}))
	t.Cleanup(srv.Close)

	oldURL := hfRevisionAPIURL
	hfRevisionAPIURL = func(repoID, revision string) string {
		return srv.URL + "/api/models/" + repoID + "/revision/" + revision
	}
	t.Cleanup(func() { hfRevisionAPIURL = oldURL })

	detail, err := resolveHFModel(context.Background(), "org/model", "main")
	if err != nil {
		t.Fatal(err)
	}
	if detail.Resolution.Source.HFRevision() != "deadbeef" {
		t.Fatalf("revision = %q", detail.Resolution.Source.HFRevision())
	}
	if !strings.Contains(string(detail.RawBody), `"modelId"`) {
		t.Fatalf("raw body missing extra HF field: %s", detail.RawBody)
	}
	if !strings.Contains(detail.RequestURL, "/api/models/org/model/revision/main") {
		t.Fatalf("request URL = %q", detail.RequestURL)
	}
}

func TestResolveHFModel_PersistsSafetensorsMetadata(t *testing.T) {
	const params = int64(1_418_996_800)
	body := `{"sha":"0fad780a534b6463e45facd96134c9f345acfa5b","usedStorage":45408720136,"pipeline_tag":"text-to-video","library_name":"diffusers","safetensors":{"parameters":{"F32":1418996800},"total":1418996800}}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)

	oldURL := hfRevisionAPIURL
	hfRevisionAPIURL = func(repoID, revision string) string {
		return srv.URL + "/api/models/" + repoID + "/revision/" + revision
	}
	t.Cleanup(func() { hfRevisionAPIURL = oldURL })

	detail, err := resolveHFModel(context.Background(), "Wan-AI/Wan2.1-T2V-1.3B-Diffusers", "main")
	if err != nil {
		t.Fatal(err)
	}
	hf := detail.Resolution.Source.HuggingFace
	if hf == nil {
		t.Fatal("missing hugging_face source")
	}
	if hf.EstimatedWeightBytes != params*4 {
		t.Fatalf("estimated_weight_bytes = %d", hf.EstimatedWeightBytes)
	}
	if hf.SafetensorsParameterTotal != params {
		t.Fatalf("parameter total = %d", hf.SafetensorsParameterTotal)
	}
	if hf.PipelineTag != "text-to-video" || hf.LibraryName != "diffusers" {
		t.Fatalf("pipeline=%q library=%q", hf.PipelineTag, hf.LibraryName)
	}
}

func TestHFRevisionAPIURL(t *testing.T) {
	for _, tc := range []struct{ base, revision, want string }{
		{"", "refs/pr/1", "https://huggingface.co/api/models/org/model/revision/refs%2Fpr%2F1"},
		{"https://example.com/hub/", "release#1", "https://example.com/hub/api/models/org/model/revision/release%231"},
	} {
		t.Setenv(defaults.HFRevisionAPIBaseEnv, tc.base)
		if got := hfRevisionAPIURL("org/model", tc.revision); got != tc.want {
			t.Errorf("revision %q: got %q, want %q", tc.revision, got, tc.want)
		}
	}
}
