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

	"lvx-deploy/internal/planner"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/state"
)

func TestAuthManifestSyncPlanned_RequiresBucketAndLiveService(t *testing.T) {
	srv := types.Service{ID: "srv-1"}
	diff := &planner.DiffResult{
		Plan: &types.Project{Services: []types.Service{srv}},
		State: &types.Project{
			StateProvider: state.ProjectProvider{
				AWS: &state.ProviderAWS{Storage: state.Storage{BucketName: "b"}},
			},
		},
	}
	if !AuthManifestSyncPlanned(SubstepsOptions{Diff: diff}) {
		t.Fatal("expected sync when service is not DELETE")
	}

	srv.OnDeploy = common.ActionDelete
	diff.Plan.Services[0] = srv
	if AuthManifestSyncPlanned(SubstepsOptions{Diff: diff}) {
		t.Fatal("expected no sync when only services are DELETE")
	}

	diff.State.StateProvider.AWS.Storage.BucketName = ""
	if AuthManifestSyncPlanned(SubstepsOptions{Diff: diff}) {
		t.Fatal("expected no sync without bucket")
	}
}

func TestStandaloneAuthManifestOperationIsVisible(t *testing.T) {
	op := planner.Operation{
		Number:        1,
		Total:         1,
		Action:        common.ActionUpdate,
		ComponentType: common.ComponentKindAuthManifest,
		ComponentID:   planner.AuthManifestsComponentID,
	}
	if got := operationTitle(op, nil); got != "Reconcile service auth manifests" {
		t.Fatalf("title = %q", got)
	}
	steps := SubstepsForOperation(op, SubstepsOptions{})
	if len(steps) != 1 || steps[0].Display != "Write pending service auth manifests to S3" {
		t.Fatalf("substeps = %+v", steps)
	}
	execPlan := &planner.ExecutionPlan{
		Diff: &planner.DiffResult{
			Plan:          &types.Project{Services: []types.Service{{ID: "srv-1"}}},
			State:         &types.Project{},
			AuthManifests: planner.AuthManifestDiff{ServiceIDs: []string{"srv-1"}, Standalone: true},
		},
		Operations: []planner.Operation{op},
	}
	out := NewFormatterFromExecutionPlan(execPlan, "lvx-plan.yaml", "lvx-state.yaml", false).
		WithEntryDiffs(true).
		WithStyles(stylesForGolden()).
		Format()
	for _, want := range []string{"1/1 Reconcile service auth manifests", "Result: PENDING (1 operation)"} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %q in plan output:\n%s", want, out)
		}
	}
	if strings.Contains(out, "No changes") {
		t.Fatalf("pending reconciliation rendered as no-op:\n%s", out)
	}
}

func TestSubstepsForOperation_DeleteCascadeOmitsAuthSync(t *testing.T) {
	diff := &planner.DiffResult{
		Plan: &types.Project{
			Services: []types.Service{{ID: "srv-1", OnDeploy: common.ActionDelete}},
		},
		State: &types.Project{
			StateProvider: state.ProjectProvider{
				AWS: &state.ProviderAWS{Storage: state.Storage{BucketName: "b"}},
			},
		},
	}
	opts := SubstepsOptions{Diff: diff}
	for _, op := range []planner.Operation{
		{Action: common.ActionDelete, ComponentType: common.ComponentKindKey},
		{Action: common.ActionDelete, ComponentType: common.ComponentKindEndpoint},
	} {
		substeps := SubstepsForOperation(op, opts)
		for _, s := range substeps {
			if strings.Contains(s.Display, authSyncSubstepDisplay) {
				t.Fatalf("%s delete should not list auth sync during full teardown", op.ComponentType)
			}
		}
	}
}
