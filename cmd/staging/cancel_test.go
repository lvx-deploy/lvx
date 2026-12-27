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

package staging

import (
	"testing"

	plantypes "lvx-deploy/internal/types/plan"
)

func TestValidateCancelOptions(t *testing.T) {
	if err := validateCancelOptions(&cancelOptions{models: []string{"mdl-a"}}); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if err := validateCancelOptions(&cancelOptions{all: true}); err != nil {
		t.Fatalf("unexpected error for --all: %v", err)
	}
	if err := validateCancelOptions(&cancelOptions{}); err == nil {
		t.Fatal("expected error when nothing selected")
	}
	if err := validateCancelOptions(&cancelOptions{all: true, models: []string{"mdl-a"}}); err == nil {
		t.Fatal("expected error when --all combined with --model")
	}
}

func TestResolveModelRefs_Dedupes(t *testing.T) {
	plan := plantypes.Project{
		Models: []plantypes.Model{{
			Component: plantypes.Component{ID: "mdl-a", Name: "tiny"},
		}},
	}
	var errs []string
	ids := resolveModelRefs(plan.Models, []string{"mdl-a", "tiny"}, &errs)
	if len(errs) != 0 {
		t.Fatalf("errs = %v", errs)
	}
	if len(ids) != 1 || ids[0] != "mdl-a" {
		t.Fatalf("ids = %#v", ids)
	}
}

func TestBuildCancelSelection_All(t *testing.T) {
	selection, errs := buildCancelSelection(plantypes.Project{}, &cancelOptions{all: true})
	if len(errs) != 0 || !selection.All {
		t.Fatalf("selection = %#v errs = %v", selection, errs)
	}
}

func TestBuildCancelSelection_NotFound(t *testing.T) {
	_, errs := buildCancelSelection(plantypes.Project{}, &cancelOptions{models: []string{"missing"}})
	if len(errs) != 1 {
		t.Fatalf("errs = %v", errs)
	}
}
