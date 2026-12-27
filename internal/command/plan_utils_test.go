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

package command

import (
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
	plantypes "lvx-deploy/internal/types/plan"
	"testing"
)

func TestEditOnDeployAfterEdit(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name           string
		deployed       bool
		existing       common.Action
		requiresDeploy bool
		want           common.Action
	}{
		{
			name:           "deployed deploy-affecting sets update",
			deployed:       true,
			existing:       common.ActionCreate,
			requiresDeploy: true,
			want:           common.ActionUpdate,
		},
		{
			name:           "deployed metadata-only preserves empty",
			deployed:       true,
			existing:       "",
			requiresDeploy: false,
			want:           "",
		},
		{
			name:           "deployed metadata-only preserves pending update",
			deployed:       true,
			existing:       common.ActionUpdate,
			requiresDeploy: false,
			want:           common.ActionUpdate,
		},
		{
			name:           "undeployed deploy-affecting without intent stays empty",
			deployed:       false,
			existing:       "",
			requiresDeploy: true,
			want:           "",
		},
		{
			name:           "undeployed preserves create",
			deployed:       false,
			existing:       common.ActionCreate,
			requiresDeploy: true,
			want:           common.ActionCreate,
		},
		{
			name:           "undeployed metadata-only preserves create",
			deployed:       false,
			existing:       common.ActionCreate,
			requiresDeploy: false,
			want:           common.ActionCreate,
		},
		{
			name:           "undeployed without intent stays empty",
			deployed:       false,
			existing:       "",
			requiresDeploy: false,
			want:           "",
		},
		{
			name:           "undeployed preserves delete",
			deployed:       false,
			existing:       common.ActionDelete,
			requiresDeploy: true,
			want:           common.ActionDelete,
		},
	}

	for _, tt := range tests {
		tt := tt
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := editOnDeployAfterEdit(tt.deployed, tt.existing, tt.requiresDeploy); got != tt.want {
				t.Fatalf("editOnDeployAfterEdit() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestRestoreComponentInPlan(t *testing.T) {
	t.Parallel()

	cs := (restoreTestHandler{}).PlanAdapter()

	project := types.Project{
		Assets: types.ProjectAssets{
			Models: []plantypes.Model{
				{Component: plantypes.Component{ID: "mdl-1", Name: "alpha", OnDeploy: common.ActionDelete}},
				{Component: plantypes.Component{ID: "mdl-2", Name: "beta"}},
			},
		},
	}

	if restored, err := cs.Restore(&project, "mdl-1"); err != nil || !restored {
		t.Fatal("expected restore to succeed for marked model")
	}
	if project.Assets.Models[0].OnDeploy != "" {
		t.Fatalf("on_deploy = %q, want empty", project.Assets.Models[0].OnDeploy)
	}
	if restored, err := cs.Restore(&project, "mdl-2"); err != nil || restored {
		t.Fatal("expected restore to fail for unmarked model")
	}
}

type restoreTestHandler struct{}

func (restoreTestHandler) PlanAdapter() TypedPlanAdapter[plantypes.Model] {
	return TypedPlanAdapter[plantypes.Model]{Kind: "model", Collection: func(p *types.Project) *[]plantypes.Model { return &p.Assets.Models }, ID: func(m plantypes.Model) string { return m.ID }, Name: func(m plantypes.Model) string { return m.Name }, Action: func(m plantypes.Model) common.Action { return m.OnDeploy }, SetAction: func(m *plantypes.Model, a common.Action) { m.OnDeploy = a }, Deployed: func(p *types.Project, id string) bool { return modelExistsInState(p.Assets.StateModels, id) }, Resolve: ResolveModelPlanRef}
}
