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

package image

import (
	"context"
	"strings"
	"testing"

	"lvx-deploy/internal/command"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/plan"
)

func TestValidateAddFlags_RequiresModel(t *testing.T) {
	v := &flagValidator{}
	errs := v.ValidateAddFlags(context.Background(), &ImageAddOptions{})
	if len(errs) == 0 {
		t.Fatal("expected validation errors")
	}
	if !strings.Contains(errs[0], "model reference argument is required") {
		t.Fatalf("errs = %v", errs)
	}
}

func TestRuntimeArgumentsValidation(t *testing.T) {
	v := &flagValidator{}
	if errs := v.ValidateAddFlags(context.Background(), &ImageAddOptions{Model: "org/model", RuntimeArgs: []string{"port=1"}}); !strings.Contains(strings.Join(errs, " "), "port") {
		t.Fatalf("expected managed port error: %v", errs)
	}
	if errs := v.ValidateEditFlags(context.Background(), &ImageEditOptions{RuntimeArgs: []string{"future=0"}}); len(errs) != 0 {
		t.Fatalf("literal zero must be accepted: %v", errs)
	}
}

func TestValidateAddFlags_AllowsHFModel(t *testing.T) {
	v := &flagValidator{}
	errs := v.ValidateAddFlags(context.Background(), &ImageAddOptions{
		Model: "BAAI/bge-small-en-v1.5",
	})
	for _, err := range errs {
		if strings.Contains(err, "is required") {
			t.Fatalf("unexpected error: %s", err)
		}
	}
}

func TestValidateAddFlags_RuntimeOptional(t *testing.T) {
	v := &flagValidator{}
	errs := v.ValidateAddFlags(context.Background(), &ImageAddOptions{
		Model: "BAAI/bge-small-en-v1.5",
	})
	for _, err := range errs {
		if strings.Contains(err, "--runtime is required") {
			t.Fatalf("runtime should be optional: %s", err)
		}
	}
}

func TestValidateAddFlags_AllowsModelID(t *testing.T) {
	v := &flagValidator{}
	errs := v.ValidateAddFlags(context.Background(), &ImageAddOptions{
		Model: "mdl-abc12345",
	})
	if len(errs) != 0 {
		t.Fatalf("unexpected errors: %v", errs)
	}
}

func TestValidateAddFlags_RejectsUnsupportedRuntimeName(t *testing.T) {
	v := &flagValidator{}
	errs := v.ValidateAddFlags(context.Background(), &ImageAddOptions{
		Model:   "BAAI/bge-small-en-v1.5",
		Runtime: "l8tst",
	})
	if len(errs) == 0 {
		t.Fatal("expected error for unsupported runtime name")
	}
}

func TestValidateAddFlags_RejectsVLLMOmniBeforePlanMutation(t *testing.T) {
	v := &flagValidator{}
	errs := v.ValidateAddFlags(context.Background(), &ImageAddOptions{
		Model:   "org/model",
		Runtime: "vllm-omni@v0.21.0",
	})
	if len(errs) == 0 || !strings.Contains(strings.Join(errs, "\n"), "Supported runtimes: vllm") {
		t.Fatalf("errors = %v", errs)
	}
}

func TestValidateAddFlags_AllowsModelName(t *testing.T) {
	v := &flagValidator{}
	errs := v.ValidateAddFlags(context.Background(), &ImageAddOptions{
		Model: "my-model",
	})
	if len(errs) != 0 {
		t.Fatalf("unexpected errors: %v", errs)
	}
}

func TestValidateAddFlags_NameOptional(t *testing.T) {
	v := &flagValidator{}
	errs := v.ValidateAddFlags(context.Background(), &ImageAddOptions{
		Model: "mdl-abc12345",
	})
	if len(errs) != 0 {
		t.Fatalf("expected no errors when name omitted, got %v", errs)
	}
}

func TestValidateAddFlags_ValidatesNameWhenProvided(t *testing.T) {
	v := &flagValidator{}
	errs := v.ValidateAddFlags(context.Background(), &ImageAddOptions{
		BaseAddOptions: command.BaseAddOptions{Name: "ab"},
		Model:          "mdl-abc12345",
	})
	if len(errs) == 0 {
		t.Fatal("expected name format error")
	}
}

func TestValidateAddFlagsWithPlan_AllowsModelPrefix(t *testing.T) {
	v := &flagValidator{}
	project := types.Project{
		Assets: types.ProjectAssets{
			Models: []plan.Model{{
				Component: plan.ComponentIDName("mdl-gpghcxl9", "TinyLlama/TinyLlama-1.1B-Chat-v1.0"),
				Ref:       "TinyLlama/TinyLlama-1.1B-Chat-v1.0",
			}},
		},
	}
	errs := v.ValidateAddFlagsWithPlan(context.Background(), &ImageAddOptions{
		BaseAddOptions: command.BaseAddOptions{Name: "tinyll5"},
		Model:          "Tiny",
	}, project)
	if len(errs) != 0 {
		t.Fatalf("unexpected errors: %v", errs)
	}
}

func TestValidateEditFlags_ValidatesNameWhenProvided(t *testing.T) {
	v := &flagValidator{}
	name := "ab"
	errs := v.ValidateEditFlags(context.Background(), &ImageEditOptions{
		BaseEditOptions: command.BaseEditOptions{Name: &name},
	})
	if len(errs) == 0 {
		t.Fatal("expected name format error")
	}
}

func TestValidateEditFlags_RejectsVLLMOmniBeforePlanMutation(t *testing.T) {
	v := &flagValidator{}
	errs := v.ValidateEditFlags(context.Background(), &ImageEditOptions{
		Runtime:    "vllm-omni",
		RuntimeSet: true,
	})
	if len(errs) == 0 || !strings.Contains(strings.Join(errs, "\n"), "Supported runtimes: vllm") {
		t.Fatalf("errors = %v", errs)
	}
}

func TestValidateLatestRuntimeSelectors(t *testing.T) {
	v := &flagValidator{}
	for _, selector := range []string{"vllm@latest", "vllm:latest", "vllm", "vllm@0.32.0"} {
		if errs := v.ValidateAddFlags(context.Background(), &ImageAddOptions{Model: "org/model", Runtime: selector}); len(errs) != 0 {
			t.Fatalf("add %s: %v", selector, errs)
		}
		if errs := v.ValidateEditFlags(context.Background(), &ImageEditOptions{Runtime: selector, RuntimeSet: true}); len(errs) != 0 {
			t.Fatalf("edit %s: %v", selector, errs)
		}
	}
	for _, selector := range []string{"vllm@nightly", "vllm@sha256:abc", "unknown@latest"} {
		if errs := v.ValidateAddFlags(context.Background(), &ImageAddOptions{Model: "org/model", Runtime: selector}); len(errs) == 0 {
			t.Fatalf("add %s accepted", selector)
		}
		if errs := v.ValidateEditFlags(context.Background(), &ImageEditOptions{Runtime: selector, RuntimeSet: true}); len(errs) == 0 {
			t.Fatalf("edit %s accepted", selector)
		}
	}
}
