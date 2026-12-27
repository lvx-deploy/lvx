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

	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

func TestClearStagedModelOnDeploy_ReadyClearsCreate(t *testing.T) {
	models := []plan.Model{{
		Component: plan.Component{ID: "mdl-a", OnDeploy: common.ActionCreate},
	}}
	stateModels := []state.Model{{
		Component: state.ComponentID("mdl-a"),
		Status:    state.ModelStatusReady,
	}}

	ClearStagedModelOnDeploy(models, stateModels)
	if models[0].OnDeploy != "" {
		t.Fatalf("on_deploy = %q, want empty", models[0].OnDeploy)
	}
}

func TestClearStagedModelOnDeploy_StagingKeepsCreate(t *testing.T) {
	models := []plan.Model{{
		Component: plan.Component{ID: "mdl-a", OnDeploy: common.ActionCreate},
	}}
	stateModels := []state.Model{{
		Component: state.ComponentID("mdl-a"),
		Status:    state.ModelStatusStaging,
	}}

	ClearStagedModelOnDeploy(models, stateModels)
	if models[0].OnDeploy != common.ActionCreate {
		t.Fatalf("on_deploy = %q, want CREATE", models[0].OnDeploy)
	}
}

func TestClearStagedModelOnDeploy_DeleteUnchanged(t *testing.T) {
	models := []plan.Model{{
		Component: plan.Component{ID: "mdl-a", OnDeploy: common.ActionDelete},
	}}
	stateModels := []state.Model{{
		Component: state.ComponentID("mdl-a"),
		Status:    state.ModelStatusReady,
	}}

	ClearStagedModelOnDeploy(models, stateModels)
	if models[0].OnDeploy != common.ActionDelete {
		t.Fatalf("on_deploy = %q, want DELETE", models[0].OnDeploy)
	}
}

func TestClearStagedOnDeploy(t *testing.T) {
	planProj := &plan.Project{
		Models: []plan.Model{{
			Component: plan.Component{ID: "mdl-a", OnDeploy: common.ActionCreate},
		}},
	}
	stateProj := &state.Project{
		Models: []state.Model{{
			Component: state.ComponentID("mdl-a"),
			Status:    state.ModelStatusReady,
		}},
	}

	ClearStagedOnDeploy(planProj, stateProj)
	if planProj.Models[0].OnDeploy != "" {
		t.Fatalf("on_deploy = %q, want empty", planProj.Models[0].OnDeploy)
	}
}

func TestClearStagedOnDeploy_ReturnsChanged(t *testing.T) {
	planProj := &plan.Project{
		Models: []plan.Model{{
			Component: plan.Component{ID: "mdl-a", OnDeploy: common.ActionCreate},
		}},
	}
	stateProj := &state.Project{
		Models: []state.Model{{
			Component: state.ComponentID("mdl-a"),
			Status:    state.ModelStatusReady,
		}},
	}

	if !ClearStagedOnDeploy(planProj, stateProj) {
		t.Fatal("expected plan change")
	}
	if ClearStagedOnDeploy(planProj, stateProj) {
		t.Fatal("expected no further changes")
	}
}
