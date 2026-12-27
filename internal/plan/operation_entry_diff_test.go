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

package plan

import (
	"strings"
	"testing"

	"lvx-deploy/internal/clioutput/styles"
	"lvx-deploy/internal/planner"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
	plantypes "lvx-deploy/internal/types/plan"
)

func TestFormatPlanDiffSection_Enabled(t *testing.T) {
	svc := types.Service{
		ID:       "srv-test0001",
		OnDeploy: common.ActionCreate,
		Plan: types.ServiceConfig{
			Name:    "api",
			ImageID: "img-test0001",
			Scaling: plantypes.ServiceScaling{MinInstances: 1, MaxInstances: 1},
		},
	}
	f := &Formatter{
		sty:               styles.New(false),
		entryDiffsEnabled: true,
		diff:              &planner.DiffResult{Plan: &types.Project{ID: "prj-test"}},
		operations: []planner.Operation{{
			Number:        1,
			Total:         1,
			Action:        common.ActionCreate,
			ComponentType: common.ComponentKindService,
			ComponentID:   svc.ID,
			ComponentName: svc.Plan.Name,
			Component:     svc,
		}},
	}

	got := f.formatPlanDiffSection()
	if !strings.Contains(got, "+ image_id: img-test0001") {
		t.Fatalf("expected YAML diff in plan diff section, got:\n%s", got)
	}
	if !strings.HasPrefix(got, "  Create service\n\n") {
		t.Fatalf("expected operation label with a blank line before the YAML, got:\n%s", got)
	}
	if strings.Contains(got, "Create service api") {
		t.Fatalf("plan diff heading should omit the component name, got:\n%s", got)
	}

	ooo := f.formatOrderOfOperations()
	if strings.Contains(ooo, "+ name:") {
		t.Fatalf("order of operations should not include YAML diff, got:\n%s", ooo)
	}
}

func TestFormatPlanDiffSection_Disabled(t *testing.T) {
	svc := types.Service{
		ID:       "srv-test0001",
		OnDeploy: common.ActionCreate,
		Plan:     types.ServiceConfig{Name: "api", ImageID: "img-test0001"},
	}
	f := &Formatter{
		sty:  styles.New(false),
		diff: &planner.DiffResult{Plan: &types.Project{ID: "prj-test"}},
		operations: []planner.Operation{{
			Number: 1, Total: 1, Action: common.ActionCreate,
			ComponentType: common.ComponentKindService,
			ComponentID:   svc.ID, ComponentName: "api", Component: svc,
		}},
	}

	if got := f.formatPlanDiffSection(); got != "" {
		t.Fatalf("plan diff section should be empty when disabled, got:\n%s", got)
	}
}

func TestFormatPlanDiffSection_DockerHubCreateUnconfiguredOmitsBlock(t *testing.T) {
	f := &Formatter{
		entryDiffsEnabled: true,
		sty:               styles.New(false),
		diff: &planner.DiffResult{
			Plan: &types.Project{
				ID: "prj-test",
				Credentials: plantypes.Credentials{
					DockerHub: plantypes.DockerHubCredentials{OnDeploy: common.ActionCreate},
				},
			},
		},
		operations: []planner.Operation{{
			Number:        1,
			Total:         1,
			Action:        common.ActionCreate,
			ComponentType: common.ComponentKindCredentials,
			ComponentID:   planner.DockerHubCredentialsComponentID,
		}},
	}
	if got := f.formatPlanDiffSection(); got != "" {
		t.Fatalf("unconfigured docker_hub CREATE (on_deploy only) should omit plan diff block, got:\n%s", got)
	}
}

func TestFormatPlanDiffSection_HuggingFaceCreateShowsEnabledIntent(t *testing.T) {
	f := &Formatter{
		entryDiffsEnabled: true,
		sty:               styles.New(false),
		diff: &planner.DiffResult{
			Plan: &types.Project{
				ID: "prj-test",
				Credentials: plantypes.Credentials{
					HuggingFace: plantypes.HuggingFaceCredentials{Enabled: true, OnDeploy: common.ActionCreate},
				},
			},
		},
		operations: []planner.Operation{{
			Number:        1,
			Total:         1,
			Action:        common.ActionCreate,
			ComponentType: common.ComponentKindCredentials,
			ComponentID:   planner.HuggingFaceCredentialsComponentID,
		}},
	}
	got := f.formatPlanDiffSection()
	if !strings.Contains(got, "+   enabled: true") {
		t.Fatalf("HF CREATE should show enabled intent, got:\n%s", got)
	}
}
