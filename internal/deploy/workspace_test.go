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

	"lvx-deploy/internal/repository"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

func TestWorkspaceOwnsDesiredAndObservedState(t *testing.T) {
	desired := plan.Project{ID: "prj-test1234", Keys: []plan.Key{{Component: plan.Component{ID: "key-test", Name: "original", OnDeploy: common.ActionCreate}}}}
	observed := state.Project{ID: desired.ID}
	repo := repository.New()
	o, err := NewOrchestrator(&desired, &observed, WithRepository(repo))
	if err != nil {
		t.Fatal(err)
	}
	if o.workspace == nil || o.StateProject != o.workspace.observed || o.projectRepository() != repo {
		t.Fatal("session does not own state or repository")
	}
	o.Project.Keys[0].Plan.Name = "view-only"
	if err := o.applyKeyMetadataUpdate(0, o.Project.Keys[0]); err != nil {
		t.Fatal(err)
	}
	checkpoint := o.planProjectForWrite()
	if checkpoint.Keys[0].Name != "original" || checkpoint.Keys[0].OnDeploy != "" {
		t.Fatalf("checkpoint did not use owned plan and explicit intent transition: %+v", checkpoint.Keys[0])
	}
	if desired.Keys[0].OnDeploy != common.ActionCreate || len(observed.Keys) != 0 {
		t.Fatal("session mutated its input plan or state")
	}
}
