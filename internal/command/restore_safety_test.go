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
	"strings"
	"testing"

	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

func TestValidateComponentRestore_BlocksStartedDeleteForEveryComponentKind(t *testing.T) {
	t.Parallel()

	deleteJournal := func() *state.AWSDeployJournal {
		return &state.AWSDeployJournal{Operation: state.OperationDelete, Status: state.StatusFailed}
	}
	project := types.Project{
		Assets: types.ProjectAssets{
			Models: []plan.Model{{Component: plan.Component{ID: "mdl-test0001", OnDeploy: common.ActionDelete}}},
			StateModels: []state.Model{{
				Component: state.ComponentID("mdl-test0001"),
				Status:    state.ModelStatusError,
				AWS:       &state.ModelAWS{DeployJournal: deleteJournal()},
			}},
			Images: []plan.Image{{Component: plan.Component{ID: "img-test0001", OnDeploy: common.ActionDelete}}},
			StateImages: []state.Image{{
				Component: state.ComponentID("img-test0001"),
				Status:    state.ImageStatusError,
				AWS:       &state.ImageAWS{DeployJournal: deleteJournal()},
			}},
		},
		Services: []types.Service{{
			ID:       "srv-test0001",
			OnDeploy: common.ActionDelete,
			State:    types.ServiceState{Status: state.ServiceStatusError, DeployJournal: deleteJournal()},
		}},
		Endpoints: []types.Endpoint{{
			ID:       "ept-test0001",
			OnDeploy: common.ActionDelete,
			State: state.Endpoint{
				Status: state.EndpointStatusError,
				AWS:    &state.EndpointAWS{DeployJournal: deleteJournal()},
			},
		}},
		Keys: []types.Key{{
			ID:       "key-test0001",
			OnDeploy: common.ActionDelete,
			State: state.Key{
				Status: state.KeyStatusError,
				AWS:    &state.KeyAWS{DeployJournal: deleteJournal()},
			},
		}},
	}

	tests := []struct {
		kind common.ComponentKind
		id   string
	}{
		{common.ComponentKindModel, "mdl-test0001"},
		{common.ComponentKindImage, "img-test0001"},
		{common.ComponentKindService, "srv-test0001"},
		{common.ComponentKindEndpoint, "ept-test0001"},
		{common.ComponentKindKey, "key-test0001"},
	}
	for _, tt := range tests {
		tt := tt
		t.Run(string(tt.kind), func(t *testing.T) {
			t.Parallel()
			err := validateComponentRestore(project, tt.kind, tt.id)
			if err == nil || !strings.Contains(err.Error(), "deletion has already started") || !strings.Contains(err.Error(), "lvx deploy") {
				t.Fatalf("validateComponentRestore() error = %v", err)
			}
		})
	}
}

func TestValidateComponentRestore_BlocksDeletingStatusWithoutJournal(t *testing.T) {
	t.Parallel()

	project := types.Project{
		Assets: types.ProjectAssets{
			StateModels: []state.Model{{Component: state.ComponentID("mdl-test0001"), Status: state.ModelStatusDeleting}},
			StateImages: []state.Image{{Component: state.ComponentID("img-test0001"), Status: state.ImageStatusDeleting}},
		},
		Services:  []types.Service{{ID: "srv-test0001", State: types.ServiceState{Status: state.ServiceStatusDeleting}}},
		Endpoints: []types.Endpoint{{ID: "ept-test0001", State: state.Endpoint{Status: state.EndpointStatusDeleting}}},
	}

	for _, tt := range []struct {
		kind common.ComponentKind
		id   string
	}{
		{common.ComponentKindModel, "mdl-test0001"},
		{common.ComponentKindImage, "img-test0001"},
		{common.ComponentKindService, "srv-test0001"},
		{common.ComponentKindEndpoint, "ept-test0001"},
	} {
		if err := validateComponentRestore(project, tt.kind, tt.id); err == nil {
			t.Fatalf("%s restore should be blocked for DELETING status", tt.kind)
		}
	}
}

func TestValidateComponentRestore_RequiresParentFirstAfterCascade(t *testing.T) {
	t.Parallel()

	project := types.Project{
		Assets: types.ProjectAssets{Images: []plan.Image{{
			Component: plan.Component{ID: "img-test0001", Name: "bundle", OnDeploy: common.ActionDelete},
		}}},
		Services: []types.Service{{
			ID:       "srv-test0001",
			OnDeploy: common.ActionDelete,
			Plan:     types.ServiceConfig{Name: "api", ImageID: "img-test0001"},
		}},
		Endpoints: []types.Endpoint{{
			ID:       "ept-test0001",
			OnDeploy: common.ActionDelete,
			Plan:     types.EndpointConfig{Name: "public", ServiceID: "srv-test0001"},
		}},
		Keys: []types.Key{{
			ID:       "key-test0001",
			OnDeploy: common.ActionDelete,
			Plan:     types.KeyConfig{Name: "team", EndpointID: "ept-test0001"},
		}},
	}

	for _, tt := range []struct {
		kind       common.ComponentKind
		id         string
		wantParent string
	}{
		{common.ComponentKindService, "srv-test0001", "image bundle (img-test0001)"},
		{common.ComponentKindEndpoint, "ept-test0001", "service api (srv-test0001)"},
		{common.ComponentKindKey, "key-test0001", "endpoint public (ept-test0001)"},
	} {
		err := validateComponentRestore(project, tt.kind, tt.id)
		if err == nil || !strings.Contains(err.Error(), tt.wantParent) || !strings.Contains(err.Error(), "restore the") {
			t.Fatalf("%s restore error = %v, want parent %q", tt.kind, err, tt.wantParent)
		}
	}

	if err := validateComponentRestore(project, common.ComponentKindImage, "img-test0001"); err != nil {
		t.Fatalf("top-level image should restore first: %v", err)
	}
	project.Assets.Images[0].OnDeploy = ""
	if err := validateComponentRestore(project, common.ComponentKindService, "srv-test0001"); err != nil {
		t.Fatalf("service should restore after image: %v", err)
	}
	project.Services[0].OnDeploy = ""
	if err := validateComponentRestore(project, common.ComponentKindEndpoint, "ept-test0001"); err != nil {
		t.Fatalf("endpoint should restore after service: %v", err)
	}
	project.Endpoints[0].OnDeploy = ""
	if err := validateComponentRestore(project, common.ComponentKindKey, "key-test0001"); err != nil {
		t.Fatalf("key should restore after endpoint: %v", err)
	}
}

func TestValidateComponentRestore_AllowsUnappliedDelete(t *testing.T) {
	t.Parallel()

	project := types.Project{Services: []types.Service{{
		ID:       "srv-test0001",
		OnDeploy: common.ActionDelete,
		State: types.ServiceState{
			Status:        state.ServiceStatusActive,
			DeployJournal: &state.AWSDeployJournal{Operation: state.OperationCreate, Status: state.StatusSuccess},
		},
	}}}
	if err := validateComponentRestore(project, common.ComponentKindService, "srv-test0001"); err != nil {
		t.Fatalf("unapplied delete should be restorable: %v", err)
	}
}
