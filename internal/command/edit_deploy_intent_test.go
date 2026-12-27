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
	"testing"

	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
	plantypes "lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

func TestEditRequiresDeploy_MetadataOnly(t *testing.T) {
	t.Parallel()

	cs := testServiceAdapter()

	before := types.Service{
		ID: "srv-1",
		Plan: types.ServiceConfig{
			Name:    "alpha",
			Desc:    "old",
			ImageID: "img-1",
			Scaling: plantypes.ServiceScaling{MinInstances: 1, MaxInstances: 2, ConcurrencyTarget: 0.5},
		},
		State: types.ServiceState{Status: state.ServiceStatusActive},
	}
	after := before
	after.Plan.Name = "beta"
	after.Plan.Desc = "new"

	if mustEditRequiresDeploy(t, cs, &before, &after) {
		t.Fatal("expected name/desc edit to not require deploy")
	}
}

func TestEditRequiresDeploy_ServiceScaling(t *testing.T) {
	t.Parallel()

	cs := testServiceAdapter()

	before := types.Service{
		ID: "srv-1",
		Plan: types.ServiceConfig{
			ImageID: "img-1",
			Scaling: plantypes.ServiceScaling{MinInstances: 1, MaxInstances: 2, ConcurrencyTarget: 0.5},
		},
	}
	after := before
	after.Plan.Scaling.ConcurrencyTarget = 0.8

	if !mustEditRequiresDeploy(t, cs, &before, &after) {
		t.Fatal("expected scaling edit to require deploy")
	}
}

func TestEditRequiresDeploy_TensorParallelSize(t *testing.T) {
	t.Parallel()

	cs := testServiceAdapter()

	before := types.Service{
		ID: "srv-1",
		Plan: types.ServiceConfig{
			ImageID: "img-1",
			Scaling: plantypes.ServiceScaling{MinInstances: 1, MaxInstances: 1},
		},
	}
	after := before
	after.Plan.TensorParallelSize = 4

	if !mustEditRequiresDeploy(t, cs, &before, &after) {
		t.Fatal("expected tensor parallel edit to require deploy")
	}
}

func TestEditRequiresDeploy_EndpointService(t *testing.T) {
	t.Parallel()

	cs := (endpointTestHandler{}).PlanAdapter()

	before := types.Endpoint{
		ID:   "ept-1",
		Plan: types.EndpointConfig{Name: "api", ServiceID: "srv-a"},
	}
	after := before
	after.Plan.ServiceID = "srv-b"

	if !mustEditRequiresDeploy(t, cs, &before, &after) {
		t.Fatal("expected service retarget edit to require deploy")
	}
}

func TestEditRequiresDeploy_EndpointPublic(t *testing.T) {
	t.Parallel()

	cs := (endpointTestHandler{}).PlanAdapter()

	before := types.Endpoint{
		ID:   "ept-1",
		Plan: types.EndpointConfig{Name: "api", RequireAuth: new(true)},
	}
	after := before
	after.Plan.RequireAuth = new(false)

	if !mustEditRequiresDeploy(t, cs, &before, &after) {
		t.Fatal("expected public flag edit to require deploy")
	}
}

func TestUpdateComponentInPlan_MetadataEditPreservesOnDeploy(t *testing.T) {
	t.Parallel()

	cs := testServiceAdapter()

	project := types.Project{
		Services: []types.Service{
			{
				ID: "srv-1",
				Plan: types.ServiceConfig{
					Name:    "alpha",
					ImageID: "img-1",
				},
				State: types.ServiceState{Status: state.ServiceStatusActive},
			},
		},
	}

	updated := project.Services[0]
	updated.Plan.Name = "beta"

	if err := cs.Update(&project, &updated, false); err != nil {
		t.Fatal(err)
	}

	if project.Services[0].OnDeploy != "" {
		t.Fatalf("on_deploy = %q, want empty after metadata-only edit", project.Services[0].OnDeploy)
	}
}

type endpointTestHandler struct{}

func (endpointTestHandler) PlanAdapter() TypedPlanAdapter[types.Endpoint] {
	return TypedPlanAdapter[types.Endpoint]{Kind: "endpoint", RequiresDeploy: EndpointEditRequiresDeploy, Collection: func(p *types.Project) *[]types.Endpoint { return &p.Endpoints }, ID: func(e types.Endpoint) string { return e.ID }, Name: func(e types.Endpoint) string { return e.Plan.Name }, Action: func(e types.Endpoint) common.Action { return e.OnDeploy }, SetAction: func(e *types.Endpoint, a common.Action) { e.OnDeploy = a }, Deployed: func(p *types.Project, id string) bool { return endpointExistsInState(p.Endpoints, id) }}
}

func TestEditRequiresDeploy_ServiceUsageLogging(t *testing.T) {
	t.Parallel()

	cs := testServiceAdapter()
	on, off := true, false

	base := func() types.Service {
		return types.Service{
			ID:   "srv-1",
			Plan: types.ServiceConfig{ImageID: "img-1"},
		}
	}

	tests := []struct {
		name   string
		mutate func(*types.Service)
		want   bool
	}{
		{"disable", func(s *types.Service) { s.Plan.Logging.Usage.Enabled = &off }, true},
		{"retention change", func(s *types.Service) { s.Plan.Logging.Usage.RetentionDays = 30 }, true},
		{"explicit defaults are not a change", func(s *types.Service) {
			s.Plan.Logging.Usage.Enabled = &on
			s.Plan.Logging.Usage.RetentionDays = plantypes.DefaultUsageLogRetentionDays
		}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			before := base()
			after := base()
			tt.mutate(&after)
			if got := mustEditRequiresDeploy(t, cs, &before, &after); got != tt.want {
				t.Fatalf("editRequiresDeploy = %v, want %v", got, tt.want)
			}
		})
	}
}

func mustEditRequiresDeploy[T any](t *testing.T, cs TypedPlanAdapter[T], before, after *T) bool {
	t.Helper()
	return cs.RequiresDeploy(*before, *after)
}
