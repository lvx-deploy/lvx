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
	plantypes "lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

func TestOrderDisplaySteps_FourModelsWithWorker(t *testing.T) {
	f := fourModelStagingFormatter(true)
	got := f.formatOrderOfOperations()

	for _, want := range []string{
		"1/2 Create project storage bucket",
		"2/2 Stage 4 models with one ephemeral worker",
		"    q1gb (mdl-w06ib01r)",
		"    q4gb (mdl-lkhzi60d)",
		"    q-audio (mdl-s8di8hmq)",
		"    tinyll (mdl-lk5obujt)",
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("expected %q in:\n%s", want, got)
		}
	}
	for _, banned := range []string{
		"Launch model staging ephemeral worker",
		"Add to staging queue",
		"One model at a time",
	} {
		if strings.Contains(got, banned) {
			t.Fatalf("unexpected %q in:\n%s", banned, got)
		}
	}
	if f.pendingOperationCount() != 2 {
		t.Fatalf("pendingOperationCount = %d, want 2", f.pendingOperationCount())
	}
}

func TestOrderDisplaySteps_FourModelsNoWorker(t *testing.T) {
	f := fourModelStagingFormatter(false)
	got := f.formatOrderOfOperations()
	if !strings.Contains(got, "Stage 4 models") {
		t.Fatalf("expected grouped title:\n%s", got)
	}
	if strings.Contains(got, "with one ephemeral worker") {
		t.Fatalf("unexpected worker phrase:\n%s", got)
	}
}

func TestOrderDisplaySteps_ImageAfterGroup(t *testing.T) {
	f := fourModelStagingFormatter(true)
	img := plantypes.Image{
		Component: plantypes.Component{ID: "img-test", Name: "bundle", OnDeploy: common.ActionStaging},
	}
	f.operations = append(f.operations, planner.Operation{
		Number:        7,
		Total:         7,
		Action:        common.ActionStaging,
		ComponentType: common.ComponentKindImage,
		ComponentID:   img.ID,
		ComponentName: img.Name,
		Component:     img,
	})
	got := f.formatOrderOfOperations()
	if !strings.Contains(got, "Build image bundle (img-test)") {
		t.Fatalf("expected image step after group:\n%s", got)
	}
}

func TestOrderDisplaySteps_ModelDeleteNotInGroup(t *testing.T) {
	f := fourModelStagingFormatter(true)
	mdl := plantypes.Model{
		Component: plantypes.Component{ID: "mdl-old", Name: "old", OnDeploy: common.ActionDelete},
	}
	f.operations = append(f.operations, planner.Operation{
		Number:        8,
		Total:         8,
		Action:        common.ActionDelete,
		ComponentType: common.ComponentKindModel,
		ComponentID:   mdl.ID,
		ComponentName: mdl.Name,
		Component:     mdl,
	})
	got := f.formatOrderOfOperations()
	if !strings.Contains(got, "Delete model old (mdl-old)") {
		t.Fatalf("expected delete line:\n%s", got)
	}
	if strings.Contains(got, "    old (mdl-old)") {
		t.Fatalf("delete must not be nested under staging group:\n%s", got)
	}
}

func TestOrderDisplaySteps_VerboseLaunchSubstepOnly(t *testing.T) {
	f := fourModelStagingFormatter(true)
	f.verbose = true
	got := f.formatOrderOfOperations()
	if strings.Count(got, "Launch model staging ephemeral worker") != 1 {
		t.Fatalf("expected one launch substep:\n%s", got)
	}
	if strings.Contains(got, "Add to staging queue") {
		t.Fatalf("unexpected queue substep:\n%s", got)
	}
}

func TestOrderDisplaySteps_ModelRetrySuffix(t *testing.T) {
	f := fourModelStagingFormatter(true)
	f.diff.State = &types.Project{
		ID: "prj-test",
		Assets: types.ProjectAssets{
			StateModels: []state.Model{{
				Component: state.Component{ID: "mdl-lkhzi60d"},
				Status:    state.ModelStatusError,
			}},
		},
	}
	got := f.formatOrderOfOperations()
	if !strings.Contains(got, "q4gb (mdl-lkhzi60d)  retry") {
		t.Fatalf("expected retry suffix:\n%s", got)
	}
}

func TestPlanDiffModelStagingGroupedNote(t *testing.T) {
	f := fourModelStagingFormatter(true)
	f.entryDiffsEnabled = true
	notes := f.planDiffPartialCoverageNotes()
	found := false
	for _, n := range notes {
		if strings.Contains(n, "runs them as one staging job") {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("expected grouped staging note, got %v", notes)
	}
}

func fourModelStagingFormatter(withWorker bool) *Formatter {
	models := []plantypes.Model{
		{Component: plantypes.Component{ID: "mdl-w06ib01r", Name: "q1gb", OnDeploy: common.ActionStaging}, Ref: "a"},
		{Component: plantypes.Component{ID: "mdl-lkhzi60d", Name: "q4gb", OnDeploy: common.ActionStaging}, Ref: "b"},
		{Component: plantypes.Component{ID: "mdl-s8di8hmq", Name: "q-audio", OnDeploy: common.ActionStaging}, Ref: "c"},
		{Component: plantypes.Component{ID: "mdl-lk5obujt", Name: "tinyll", OnDeploy: common.ActionStaging}, Ref: "d"},
	}
	var ops []planner.Operation
	counter := 1
	total := 6
	if !withWorker {
		total = 5
	}
	ops = append(ops, planner.Operation{
		Number:        counter,
		Total:         total,
		Action:        common.ActionCreate,
		ComponentType: common.ComponentKindProjectStorage,
		ComponentID:   planner.ProjectStorageComponentID,
		ComponentName: "Project storage",
	})
	counter++
	for _, m := range models {
		ops = append(ops, planner.Operation{
			Number:        counter,
			Total:         total,
			Action:        common.ActionStaging,
			ComponentType: common.ComponentKindModel,
			ComponentID:   m.ID,
			ComponentName: m.Name,
			Component:     m,
		})
		counter++
	}
	if withWorker {
		ops = append(ops, planner.Operation{
			Number:        counter,
			Total:         total,
			Action:        common.ActionStaging,
			ComponentType: common.ComponentKindStagingWorker,
			ComponentID:   planner.ModelStagingWorkerComponentID,
			ComponentName: "Model staging worker",
		})
	}
	return &Formatter{
		diff: &planner.DiffResult{
			Plan: &types.Project{
				ID:   "prj-test",
				Name: "lvx-test4",
				Assets: types.ProjectAssets{
					Models: models,
				},
			},
			State: &types.Project{ID: "prj-test"},
		},
		operations: ops,
		sty:        stylesForGolden(),
	}
}
