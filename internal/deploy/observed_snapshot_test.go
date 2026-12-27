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

package deploy

import (
	"testing"
	"time"

	"lvx-deploy/internal/repository"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

func TestObservedIdentityInitializedOnConstruction(t *testing.T) {
	created := time.Date(2025, 1, 2, 3, 4, 5, 0, time.UTC)
	desired := plan.Project{ID: "prj-test1234", Name: "desired", Desc: "description", Meta: common.ProjectMeta{CreatedAt: created}}
	observed := state.Project{}
	o, err := NewOrchestrator(&desired, &observed)
	if err != nil {
		t.Fatal(err)
	}
	if observed.ID != "" || observed.Name != "" || !observed.Meta.CreatedAt.IsZero() {
		t.Fatal("construction mutated the caller's state")
	}
	if o.StateProject.ID != desired.ID || o.StateProject.Name != desired.Name || o.StateProject.Desc != desired.Desc || !o.StateProject.Meta.CreatedAt.Equal(created) {
		t.Fatalf("observed identity was not initialized: %+v", o.StateProject)
	}
	// Subsequent plan changes must not act as a checkpoint-time repair.
	o.Project.Name = "changed"
	if got := o.stateProjectForWrite(); got.Name != "desired" || got.ID != desired.ID || !got.Meta.CreatedAt.Equal(created) {
		t.Fatalf("checkpoint did not preserve initialized identity: %+v", got)
	}
}

func TestObservedIdentityPreservesExistingValues(t *testing.T) {
	created := time.Date(2024, 1, 2, 3, 4, 5, 0, time.UTC)
	observed := state.Project{ID: "prj-old", Name: "old", Desc: "old description", Meta: common.ProjectMeta{CreatedAt: created}}
	initializeObservedIdentity(&observed, plan.Project{ID: "prj-new", Name: "new", Desc: "new description"})
	if observed.ID != "prj-old" || observed.Name != "old" || observed.Desc != "old description" || !observed.Meta.CreatedAt.Equal(created) {
		t.Fatalf("existing state identity changed: %+v", observed)
	}
}

func TestCheckpointNormalizationDoesNotMutateObservedState(t *testing.T) {
	t.Chdir(t.TempDir())
	repo := repository.New()
	service := types.Service{ID: "srv-test", State: types.ServiceState{Status: state.ServiceStatusActive,
		DeployJournal: &state.AWSDeployJournal{Operation: state.OperationCreate, Status: state.StatusSuccess,
			Steps: map[string]state.Step{"step": {Status: state.StatusSuccess}}}}}
	o := &Orchestrator{
		Project: &types.Project{ID: "prj-test1234"},
		StateProject: testObserved(&types.Project{ID: "prj-test1234", Services: []types.Service{service}, Assets: types.ProjectAssets{
			StateImages: []state.Image{{Component: state.ComponentID("img-test"), Status: state.ImageStatusReady, Build: state.ImageBuild{TaskID: "tsk-finished"}}},
		}}),
	}
	attachTestWorkspace(o, repo)
	if err := o.WriteObservedState(); err != nil {
		t.Fatal(err)
	}
	if o.StateProject.Images[0].Build.TaskID != "tsk-finished" || len(o.StateProject.Services[0].AWS.DeployJournal.Steps) != 1 {
		t.Fatal("state normalization mutated the live observed project")
	}
	reloaded, err := repo.ReadState()
	if err != nil {
		t.Fatal(err)
	}
	if reloaded.Images[0].Build.TaskID != "" || reloaded.Services[0].AWS == nil || len(reloaded.Services[0].AWS.DeployJournal.Steps) != 0 {
		t.Fatalf("persisted state was not normalized: %+v", reloaded)
	}
}
