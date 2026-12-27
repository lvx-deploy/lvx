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

package command

import (
	"strings"
	"testing"

	"lvx-deploy/internal/types/plan"
)

func testModels() []plan.Model {
	return []plan.Model{
		{Component: plan.ComponentIDName("mdl-abc12345", "alpha")},
		{Component: plan.ComponentIDName("mdl-abc1de23", "beta")},
		{Component: plan.Component{ID: "mdl-zzzzzzzz"}},
	}
}

func TestResolveComponentRef_ExactIDAndName(t *testing.T) {
	models := testModels()
	idFn := func(m plan.Model) string { return m.ID }
	nameFn := func(m plan.Model) string { return m.Name }

	got, err := ResolveComponentRef(models, "mdl-abc12345", idFn, nameFn, "model")
	if err != nil || got == nil || got.ID != "mdl-abc12345" {
		t.Fatalf("exact id: got=%v err=%v", got, err)
	}

	got, err = ResolveComponentRef(models, "alpha", idFn, nameFn, "model")
	if err != nil || got == nil || got.Name != "alpha" {
		t.Fatalf("exact name: got=%v err=%v", got, err)
	}
}

func TestResolveComponentRef_IDPrefix(t *testing.T) {
	models := testModels()
	idFn := func(m plan.Model) string { return m.ID }
	nameFn := func(m plan.Model) string { return m.Name }

	got, err := ResolveComponentRef(models, "mdl-ab", idFn, nameFn, "model")
	if err == nil || !strings.Contains(err.Error(), "ambiguous") {
		t.Fatalf("short kind-prefixed prefix should be ambiguous between abc* models: got=%v err=%v", got, err)
	}

	got, err = ResolveComponentRef(models, "mdl-abc1234", idFn, nameFn, "model")
	if err != nil || got == nil || got.ID != "mdl-abc12345" {
		t.Fatalf("full id prefix: got=%v err=%v", got, err)
	}

	got, err = ResolveComponentRef(models, "abc1234", idFn, nameFn, "model")
	if err != nil || got == nil || got.ID != "mdl-abc12345" {
		t.Fatalf("suffix prefix: got=%v err=%v", got, err)
	}

	got, err = ResolveComponentRef(models, "zzzz", idFn, nameFn, "model")
	if err != nil || got == nil || got.ID != "mdl-zzzzzzzz" {
		t.Fatalf("unnamed suffix prefix: got=%v err=%v", got, err)
	}

	got, err = ResolveComponentRef([]plan.Model{{Component: plan.Component{ID: "mdl-lt2zyvvk"}}}, "mdl-lt", idFn, nameFn, "model")
	if err != nil || got == nil || got.ID != "mdl-lt2zyvvk" {
		t.Fatalf("two-char kind-prefixed prefix: got=%v err=%v", got, err)
	}
}

func TestResolveComponentRef_AmbiguousIDPrefix(t *testing.T) {
	models := testModels()
	idFn := func(m plan.Model) string { return m.ID }
	nameFn := func(m plan.Model) string { return m.Name }

	_, err := ResolveComponentRef(models, "mdl-abc1", idFn, nameFn, "model")
	if err == nil || !strings.Contains(err.Error(), "ambiguous") {
		t.Fatalf("expected ambiguous error, got %v", err)
	}
}

func TestResolveComponentRef_ShortPrefixUnique(t *testing.T) {
	idFn := func(m plan.Model) string { return m.ID }
	nameFn := func(m plan.Model) string { return m.Name }

	got, err := ResolveComponentRef([]plan.Model{{Component: plan.Component{ID: "mdl-lt2zyvvk"}}}, "mdl-l", idFn, nameFn, "model")
	if err != nil || got == nil || got.ID != "mdl-lt2zyvvk" {
		t.Fatalf("single-char suffix after kind prefix: got=%v err=%v", got, err)
	}

	got, err = ResolveComponentRef([]plan.Model{{Component: plan.Component{ID: "mdl-lt2zyvvk"}}}, "mdl", idFn, nameFn, "model")
	if err != nil || got == nil || got.ID != "mdl-lt2zyvvk" {
		t.Fatalf("kind token alone with one model: got=%v err=%v", got, err)
	}
}

func TestResolveComponentRef_ShortPrefixAmbiguous(t *testing.T) {
	models := testModels()
	idFn := func(m plan.Model) string { return m.ID }
	nameFn := func(m plan.Model) string { return m.Name }

	_, err := ResolveComponentRef(models, "mdl", idFn, nameFn, "model")
	if err == nil || !strings.Contains(err.Error(), "ambiguous") {
		t.Fatalf("expected ambiguous for mdl with multiple models, got %v", err)
	}

	_, err = ResolveComponentRef(models, "abc", idFn, nameFn, "model")
	if err == nil || !strings.Contains(err.Error(), "ambiguous") {
		t.Fatalf("expected ambiguous for abc suffix with multiple models, got %v", err)
	}
}

func TestResolveComponentRef_NamePrefix(t *testing.T) {
	models := testModels()
	idFn := func(m plan.Model) string { return m.ID }
	nameFn := func(m plan.Model) string { return m.Name }

	got, err := ResolveComponentRef(models, "alph", idFn, nameFn, "model")
	if err != nil || got == nil || got.Name != "alpha" {
		t.Fatalf("name prefix: got=%v err=%v", got, err)
	}
}

func TestResolveModelPlanRef_ExactAndPrefixRef(t *testing.T) {
	models := []plan.Model{
		{
			Component: plan.ComponentIDName("mdl-aaaaaaaa", "llama-1b"),
			Ref:       "meta-llama/Llama-3.2-1B",
		},
		{
			Component: plan.ComponentIDName("mdl-bbbbbbbb", "llama-3b"),
			Ref:       "meta-llama/Llama-3.2-3B",
		},
	}

	got, err := ResolveModelPlanRef(models, "meta-llama/Llama-3.2-1B")
	if err != nil || got == nil || got.ID != "mdl-aaaaaaaa" {
		t.Fatalf("exact ref: got=%v err=%v", got, err)
	}

	got, err = ResolveModelPlanRef(models, "meta-llama/Llama-3.2-1")
	if err != nil || got == nil || got.ID != "mdl-aaaaaaaa" {
		t.Fatalf("unique ref prefix: got=%v err=%v", got, err)
	}

	_, err = ResolveModelPlanRef(models, "meta-llama/Llama-3.2")
	if err == nil || !strings.Contains(err.Error(), "ambiguous") {
		t.Fatalf("expected ambiguous ref prefix error, got %v", err)
	}
}

func TestResolveComponentRef_AmbiguousNamePrefix(t *testing.T) {
	models := []plan.Model{
		{Component: plan.ComponentIDName("mdl-aaaaaaaa", "prod-api")},
		{Component: plan.ComponentIDName("mdl-bbbbbbbb", "prod-worker")},
	}
	idFn := func(m plan.Model) string { return m.ID }
	nameFn := func(m plan.Model) string { return m.Name }

	_, err := ResolveComponentRef(models, "prod", idFn, nameFn, "model")
	if err == nil || !strings.Contains(err.Error(), "ambiguous") {
		t.Fatalf("expected ambiguous name prefix error, got %v", err)
	}
}
