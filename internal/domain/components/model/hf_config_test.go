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
	"testing"

	"lvx-deploy/internal/types/plan"
)

func TestParseHFConfigContext(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		limit      int
	}{
		{"text", `{"architectures":["Qwen2ForCausalLM"],"model_type":"qwen2","max_position_embeddings":32768,"rope_scaling":null}`, 32768},
		{"nested", `{"architectures":["Qwen3_5ForConditionalGeneration"],"model_type":"qwen3_5","text_config":{"model_type":"qwen3_5_text","max_position_embeddings":262144,"rope_parameters":{"rope_type":"default","rope_theta":10000}}}`, 262144},
		{"scaled unknown", `{"model_type":"mistral3","text_config":{"max_position_embeddings":262144,"rope_parameters":{"rope_type":"yarn","factor":16}}}`, 0},
		{"malformed scaling unknown", `{"model_type":"test","max_position_embeddings":42,"rope_scaling":{"factor":2}}`, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			config := parseHFConfig([]byte(tc.body))
			if config == nil || config.MaxModelLen != tc.limit {
				t.Fatalf("config = %+v, want limit %d", config, tc.limit)
			}
		})
	}
	if parseHFConfig([]byte(`{"sha":"123"}`)) != nil {
		t.Fatal("API response must not be treated as model config")
	}
}

func TestFetchHFConfigUsesPinnedRevisionAndCredential(t *testing.T) {
	t.Setenv(plan.EnvVarHuggingFaceToken, "fixture-private-token")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/org/model/resolve/deadbeef/config.json" {
			t.Errorf("unexpected config path %s", r.URL.Path)
		}
		if r.Header.Get("Authorization") != "Bearer fixture-private-token" {
			t.Error("missing auth")
		}
		_, _ = w.Write([]byte(`{"model_type":"qwen2","max_position_embeddings":32768}`))
	}))
	defer server.Close()
	got := fetchHFConfig(context.Background(), server.URL+"/api/models/org/model/revision/main", "org/model", "deadbeef")
	if got == nil || got.MaxModelLen != 32768 {
		t.Fatalf("config = %+v", got)
	}
}
