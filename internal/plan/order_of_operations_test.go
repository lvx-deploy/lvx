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
)

func TestRenderOperation_VerboseServiceUsesJournalSteps(t *testing.T) {
	f := &Formatter{
		diff: &planner.DiffResult{
			Plan:  &types.Project{ID: "prj-test"},
			State: &types.Project{ID: "prj-test"},
		},
		operations: []planner.Operation{{
			Number:        1,
			Total:         1,
			Action:        common.ActionCreate,
			ComponentType: common.ComponentKindService,
			ComponentID:   "srv-test",
			ComponentName: "tinysrv",
		}},
		verbose: true,
		sty:     styles.New(false),
	}

	got := f.formatOrderOfOperations()
	for _, want := range []string{
		"Create IAM role",
		"Create CloudWatch log group",
		"Create security group",
		"Wait for inference server",
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("expected %q in verbose service output:\n%s", want, got)
		}
	}
}

func TestRenderOperation_VerboseNetworkUsesJournalSteps(t *testing.T) {
	net := &types.Network{}
	f := &Formatter{
		diff: &planner.DiffResult{
			Plan:  &types.Project{ID: "prj-test"},
			State: &types.Project{ID: "prj-test"},
		},
		operations: []planner.Operation{{
			Number:        1,
			Total:         1,
			Action:        common.ActionCreate,
			ComponentType: common.ComponentKindNetwork,
			ComponentID:   planner.NetworkFoundationComponentID,
			ComponentName: "foundation",
			Component:     net,
		}},
		verbose: true,
		sty:     styles.New(false),
	}

	got := f.formatOrderOfOperations()
	if !strings.Contains(got, "1/1 Create network foundation\n") {
		t.Fatalf("expected foundation label without synthetic id:\n%s", got)
	}
	if strings.Contains(got, "network-foundation") {
		t.Fatalf("expected no synthetic id in label:\n%s", got)
	}
	for _, want := range []string{
		"Create VPC",
		"Create Internet Gateway",
		"Create public subnets",
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("expected %q in verbose network output:\n%s", want, got)
		}
	}
	if strings.Contains(got, "Create public networking") {
		t.Fatalf("verbose network must use flat journal steps, not grouped labels:\n%s", got)
	}
}

func TestRenderOperation_SyntheticComponentLabels(t *testing.T) {
	f := &Formatter{
		diff: &planner.DiffResult{
			Plan:  &types.Project{ID: "prj-test"},
			State: &types.Project{ID: "prj-test"},
		},
		operations: []planner.Operation{
			{
				Number:        1,
				Total:         4,
				Action:        common.ActionCreate,
				ComponentType: common.ComponentKindNetwork,
				ComponentID:   planner.NetworkEdgeComponentID,
				ComponentName: "edge",
			},
			{
				Number:        2,
				Total:         4,
				Action:        common.ActionCreate,
				ComponentType: common.ComponentKindProjectStorage,
				ComponentID:   planner.ProjectStorageComponentID,
				ComponentName: "Project storage",
			},
			{
				Number:        3,
				Total:         4,
				Action:        common.ActionCreate,
				ComponentType: common.ComponentKindService,
				ComponentID:   "srv-test",
				ComponentName: "tinysrv",
			},
			{
				Number:        4,
				Total:         4,
				Action:        common.ActionUpdate,
				ComponentType: common.ComponentKindNetwork,
				ComponentName: "network",
			},
		},
		sty: styles.New(false),
	}

	got := f.formatOrderOfOperations()
	for _, want := range []string{
		"1/4 Create network edge",
		"2/4 Create project storage bucket",
		"3/4 Create service tinysrv (srv-test)",
		"4/4 Update network foundation",
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("expected %q in output:\n%s", want, got)
		}
	}
	for _, banned := range []string{"network-edge", "project-storage", "network ()"} {
		if strings.Contains(got, banned) {
			t.Fatalf("unexpected synthetic id suffix %q in output:\n%s", banned, got)
		}
	}
}
