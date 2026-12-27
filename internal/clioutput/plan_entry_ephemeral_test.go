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
	"strings"
	"testing"

	"lvx-deploy/internal/clioutput/styles"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/plan"
)

func TestFormatPlanEntryChange_DurablePlanFileShape_OmitsOnDeployIntent(t *testing.T) {
	plain := styles.New(false)
	entry := plan.Model{
		Component: plan.Component{Name: "weights", ID: "mdl-1", OnDeploy: common.ActionCreate},
		Ref:       "org/weights",
	}
	got, err := FormatPlanEntryChange(plain, nil, entry, WithDurablePlanFileShape())
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(got, "on_deploy") {
		t.Fatalf("durable plan diff should omit on_deploy:\n%s", got)
	}
}

func TestFormatPlanEntryChange_DurablePlanFileShape_DeleteShowsRemoval(t *testing.T) {
	plain := styles.New(false)
	before := plan.Model{
		Component: plan.Component{Name: "weights", ID: "mdl-1"},
		Ref:       "org/weights",
	}
	after := plan.Model{
		Component: plan.Component{Name: "weights", ID: "mdl-1", OnDeploy: common.ActionDelete},
		Ref:       "org/weights",
	}
	got, err := FormatPlanEntryChange(plain, before, after, WithDurablePlanFileShape())
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(got, "on_deploy") {
		t.Fatalf("durable plan diff should omit on_deploy:\n%s", got)
	}
	if !strings.Contains(got, "- name: weights") {
		t.Fatalf("expected removal lines:\n%s", got)
	}
}

func TestFormatPlanEntryChange_PostMutation_ShowsOnDeployIntent(t *testing.T) {
	plain := styles.New(false)
	before := plan.Model{Component: plan.Component{Name: "weights", ID: "mdl-1"}, Ref: "org/weights"}
	after := before
	after.OnDeploy = common.ActionDelete
	got, err := FormatPlanEntryChange(plain, before, after)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got, "+ on_deploy: DELETE") {
		t.Fatalf("post-mutation diff should show on_deploy added to plan:\n%s", got)
	}
}
