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

package validation

import (
	"strings"
	"testing"

	"lvx-deploy/internal/types/plan"
)

func TestServiceModelSelector(t *testing.T) {
	if err := ServiceModelSelector(""); err == nil {
		t.Fatal("expected error for empty model")
	}
	if err := ServiceModelSelector("BAAI/bge-small-en-v1.5"); err != nil {
		t.Fatalf("HF ref: %v", err)
	}
	if err := ServiceModelSelector("mdl-abc12345"); err != nil {
		t.Fatalf("model id: %v", err)
	}
	if err := ServiceModelSelector("my-model"); err != nil {
		t.Fatalf("model name: %v", err)
	}
	if err := ServiceModelSelector("bad name"); err == nil {
		t.Fatal("expected error for invalid model selector")
	}
}

func TestImageModelSelector_PlanPrefix(t *testing.T) {
	models := []plan.Model{{
		Component: plan.ComponentIDName("mdl-gpghcxl9", "TinyLlama/TinyLlama-1.1B-Chat-v1.0"),
		Ref:       "TinyLlama/TinyLlama-1.1B-Chat-v1.0",
	}}
	if err := ImageModelSelector("Tiny", models); err != nil {
		t.Fatalf("name prefix: %v", err)
	}
	if err := ImageModelSelector("Tiny", nil); err == nil {
		t.Fatal("expected syntax error without plan")
	}
	if err := ImageModelSelector("NOTINPLAN", models); err == nil {
		t.Fatal("expected not found error")
	}
}

func TestImageModelSelector_AmbiguousPrefix(t *testing.T) {
	models := []plan.Model{
		{Component: plan.ComponentIDName("mdl-aaaaaaaa", "alpha"), Ref: "acme.w/foo"},
		{Component: plan.ComponentIDName("mdl-bbbbbbbb", "beta"), Ref: "acme.w/bar"},
	}
	err := ImageModelSelector("acme.w", models)
	if err == nil || !strings.Contains(err.Error(), "ambiguous") {
		t.Fatalf("expected ambiguous error, got %v", err)
	}
}

func TestServiceRuntimeSelector(t *testing.T) {
	if err := ServiceRuntimeSelector(""); err != nil {
		t.Fatalf("empty runtime should be allowed: %v", err)
	}
	if err := ServiceRuntimeSelector("vllm"); err != nil {
		t.Fatalf("catalog runtime: %v", err)
	}
	if err := ServiceRuntimeSelector("vllm@v0.26.0"); err != nil {
		t.Fatalf("catalog runtime with version: %v", err)
	}
	if err := ServiceRuntimeSelector("vllm-omni"); err == nil || !strings.Contains(err.Error(), "Supported runtimes: vllm") {
		t.Fatalf("vllm-omni should be rejected with vllm guidance: %v", err)
	}
	if err := ServiceRuntimeSelector("vllm-omni@v0.21.0"); err == nil {
		t.Fatal("expected versioned vllm-omni runtime to be rejected")
	}
	if err := ServiceRuntimeSelector("l8tst"); err == nil {
		t.Fatal("expected error for unsupported runtime name")
	}
	if err := ServiceRuntimeSelector("ghcr.io/org/image:tag"); err == nil {
		t.Fatal("expected error for custom container image ref")
	}
	if err := ServiceRuntimeSelector("not valid!"); err == nil {
		t.Fatal("expected error for invalid runtime selector")
	}
}
