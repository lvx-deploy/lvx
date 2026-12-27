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

	"lvx-deploy/internal/defaults"
	"lvx-deploy/internal/planner"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
	plantypes "lvx-deploy/internal/types/plan"
)

func TestFormat_PlanDiffPartialCoverageNote(t *testing.T) {
	net := &types.Network{
		Plan: types.NetworkConfig{
			Foundation: types.NetworkFoundationConfig{
				OnDeploy:  common.ActionCreate,
				Enabled:   false,
				CIDR:      plantypes.DefaultNetworkCIDR,
				ZoneCount: plantypes.DefaultNetworkZoneCount,
			},
		},
	}
	planProj := &types.Project{
		ID:   "prj-test0001",
		Name: "lvx-test",
		Provider: plantypes.Provider{
			AWS: &plantypes.ProviderAWS{Region: "us-west-2"},
		},
		Network: net,
		Credentials: plantypes.Credentials{
			DockerHub: plantypes.DockerHubCredentials{
				OnDeploy: common.ActionCreate,
				Username: "dockeruser",
			},
		},
	}
	execPlan, err := planner.BuildExecutionPlan(planProj, &types.Project{ID: planProj.ID}, planner.ExecutionPlanOptions{
		Mode: planner.PlanModeLocal,
	})
	if err != nil {
		t.Fatal(err)
	}
	f := NewFormatterFromExecutionPlan(execPlan, defaults.PlanFileName, defaults.StateFileName, false).
		WithEntryDiffs(true).
		WithStyles(stylesForGolden())

	out := f.Format()
	if !strings.Contains(out, "Plan Diff Summary") {
		t.Fatalf("expected plan diff section, got:\n%s", out)
	}
	if !strings.Contains(out, "Create network foundation") {
		t.Fatalf("expected network foundation in plan diff, got:\n%s", out)
	}
	if !strings.Contains(out, "Create project storage bucket") {
		t.Fatalf("expected storage in order of operations, got:\n%s", out)
	}
	if strings.Contains(out, "Order of Operations lists") {
		t.Fatalf("partial coverage explanation should require verbose output:\n%s", out)
	}
	f.verbose = true
	out = f.Format()
	if !strings.Contains(out, "Order of Operations lists 3 pending steps") {
		t.Fatalf("expected partial coverage note, got:\n%s", out)
	}
	if !strings.Contains(out, "YAML for 2 of them") {
		t.Fatalf("expected partial coverage block count, got:\n%s", out)
	}
}

func TestPlanDiffPartialCoverageNotes_SkippedWhenAllOpsHaveBlocks(t *testing.T) {
	svc := types.Service{
		ID:       "srv-test0001",
		OnDeploy: common.ActionCreate,
		Plan: types.ServiceConfig{
			Name:    "api",
			ImageID: "img-test0001",
		},
	}
	f := &Formatter{
		verbose:           true,
		entryDiffsEnabled: true,
		sty:               stylesForGolden(),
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
	if notes := f.planDiffPartialCoverageNotes(); len(notes) != 0 {
		t.Fatalf("expected no partial coverage note, got %v", notes)
	}
}
