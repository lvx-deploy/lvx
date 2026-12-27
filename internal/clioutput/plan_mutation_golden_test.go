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

package clioutput

import (
	"testing"

	"lvx-deploy/internal/planpreview"
	"lvx-deploy/internal/types/common"
	plantypes "lvx-deploy/internal/types/plan"
)

func TestPlanMutationOutcome_ComponentRestoreGoldens(t *testing.T) {
	tests := []struct {
		name          string
		kind          string
		successCode   string
		label         string
		before, after any
	}{
		{
			name: "model", kind: "model", successCode: OKModelRestored, label: "weights (mdl-test0001)",
			before: plantypes.Model{Component: plantypes.Component{Name: "weights", ID: "mdl-test0001", OnDeploy: common.ActionDelete}, Ref: "org/weights"},
			after:  plantypes.Model{Component: plantypes.Component{Name: "weights", ID: "mdl-test0001"}, Ref: "org/weights"},
		},
		{
			name: "image", kind: "image", successCode: OKImageRestored, label: "bundle (img-test0001)",
			before: plantypes.Image{Component: plantypes.Component{Name: "bundle", ID: "img-test0001", OnDeploy: common.ActionDelete}, ModelID: "mdl-test0001", InstanceType: "g5.xlarge"},
			after:  plantypes.Image{Component: plantypes.Component{Name: "bundle", ID: "img-test0001"}, ModelID: "mdl-test0001", InstanceType: "g5.xlarge"},
		},
		{
			name: "service", kind: "service", successCode: OKServiceRestored, label: "api (srv-test0001)",
			before: plantypes.Service{Component: plantypes.Component{Name: "api", ID: "srv-test0001", OnDeploy: common.ActionDelete}, ImageID: "img-test0001"},
			after:  plantypes.Service{Component: plantypes.Component{Name: "api", ID: "srv-test0001"}, ImageID: "img-test0001"},
		},
		{
			name: "endpoint", kind: "endpoint", successCode: OKEndpointRestored, label: "public (ept-test0001)",
			before: plantypes.Endpoint{Component: plantypes.Component{Name: "public", ID: "ept-test0001", OnDeploy: common.ActionDelete}, ServiceID: "srv-test0001", PathPrefix: "/"},
			after:  plantypes.Endpoint{Component: plantypes.Component{Name: "public", ID: "ept-test0001"}, ServiceID: "srv-test0001", PathPrefix: "/"},
		},
		{
			name: "key", kind: "key", successCode: OKKeyRestored, label: "team (key-test0001)",
			before: plantypes.Key{Component: plantypes.Component{Name: "team", ID: "key-test0001", OnDeploy: common.ActionDelete}, EndpointID: "ept-test0001", RateLimitPerMin: 60},
			after:  plantypes.Key{Component: plantypes.Component{Name: "team", ID: "key-test0001"}, EndpointID: "ept-test0001", RateLimitPerMin: 60},
		},
	}

	for _, tt := range tests {
		tc := tt
		t.Run(tc.name, func(t *testing.T) {
			got := formatPlanMutationGolden(t, PlanMutationOutcome{
				Success: DefaultMessageRegistry.Get(tc.successCode, tc.label),
				Before:  tc.before,
				After:   tc.after,
				Messages: []Message{
					DefaultMessageRegistry.Get(InfoComponentNoLongerPlannedDelete, tc.kind),
				},
				NextSteps: true,
			})
			name := "plan_mutation_restore_" + tc.name
			AssertDocumentInvariants(t, name, got)
			AssertGolden(t, name, got)
		})
	}
}

func TestPlanMutationOutcome_AddModelGolden(t *testing.T) {
	entry := plantypes.Model{
		Component: plantypes.Component{Name: "demo", ID: "mdl-test0001", OnDeploy: common.ActionCreate},
		Ref:       "org/demo",
	}
	msg := SuccessMessage("OK", "Title", "Model demo added to lvx-plan.yaml")
	got := formatPlanMutationGolden(t, PlanMutationOutcome{
		Success:   msg,
		Before:    nil,
		After:     entry,
		NextSteps: true,
	})
	AssertDocumentInvariants(t, "plan_mutation_add_model", got)
	AssertGolden(t, "plan_mutation_add_model", got)
}

func TestPlanMutationOutcome_EditServiceScalingGolden(t *testing.T) {
	before := plantypes.Service{
		Component: plantypes.Component{Name: "api", ID: "srv-test0001"},
		ImageID:   "img-test0001",
		Scaling:   plantypes.ServiceScaling{MinInstances: 1, MaxInstances: 1},
	}
	after := before
	after.Scaling.MinInstances = 0
	after.Scaling.MaxInstances = 0
	after.OnDeploy = common.ActionUpdate
	msg := SuccessMessage("OK", "Title", "Service api updated in lvx-plan.yaml")
	got := formatPlanMutationGolden(t, PlanMutationOutcome{
		Success:   msg,
		Before:    before,
		After:     after,
		NextSteps: true,
	})
	AssertDocumentInvariants(t, "plan_mutation_edit_service_scaling", got)
	AssertGolden(t, "plan_mutation_edit_service_scaling", got)
}

func TestPlanMutationOutcome_SoftDeleteGolden(t *testing.T) {
	entry := plantypes.Model{
		Component: plantypes.Component{Name: "weights", ID: "mdl-test0001", OnDeploy: common.ActionDelete},
		Ref:       "org/weights",
	}
	before := entry
	before.OnDeploy = ""
	after := entry
	msg := SuccessMessage("OK", "Title", "Model weights marked for deletion in lvx-plan.yaml")
	got := formatPlanMutationGolden(t, PlanMutationOutcome{
		Success:   msg,
		Before:    before,
		After:     after,
		NextSteps: true,
	})
	AssertDocumentInvariants(t, "plan_mutation_soft_delete", got)
	AssertGolden(t, "plan_mutation_soft_delete", got)
}

func TestPlanMutationOutcome_KeyRotateGolden(t *testing.T) {
	before := plantypes.Key{
		Component: plantypes.Component{
			Name: "api",
			ID:   "key-test0001",
		},
		EndpointID:      "ept-test0001",
		RateLimitPerMin: 100,
	}
	after := before
	after.OnDeploy = common.ActionRotate
	msg := SuccessMessage("OK", "Title", "Key api marked for rotation in lvx-plan.yaml")
	got := formatPlanMutationGolden(t, PlanMutationOutcome{
		Success:   msg,
		Before:    before,
		After:     after,
		NextSteps: true,
	})
	AssertDocumentInvariants(t, "plan_mutation_key_rotate", got)
	AssertGolden(t, "plan_mutation_key_rotate", got)
}

func TestPlanMutationOutcome_ContinuedWithNextStepsGolden(t *testing.T) {
	before := planpreview.CredentialsEntry(plantypes.DefaultCredentials())
	after := planpreview.CredentialsEntry(plantypes.Credentials{
		DockerHub:   plantypes.DockerHubCredentials{Username: "demo", OnDeploy: common.ActionCreate},
		HuggingFace: plantypes.EmptyHuggingFaceCredentials(),
	})
	got := formatPlanMutationGolden(t, PlanMutationOutcome{
		Success: SuccessMessage("OK", "Title", "Docker Hub username demo added to lvx-plan.yaml"),
		Before:  before,
		After:   after,
		Messages: []Message{
			DefaultMessageRegistry.Get(InfoCredentialEnvHint, "DOCKER_HUB_TOKEN", "DOCKER_HUB_TOKEN", "<your-dockerhub-pat>"),
			InfoMessage("INFO", "Title", "Second follow-up block"),
		},
		NextSteps: true,
	})
	AssertDocumentInvariants(t, "plan_mutation_continued_next_steps", got)
	AssertGolden(t, "plan_mutation_continued_next_steps", got)
}

func formatPlanMutationGolden(t *testing.T, o PlanMutationOutcome) string {
	t.Helper()
	cp := NewTestConsolePresenter(nil, nil)
	cp.DisableColors()
	return FormatPlanMutationOutcome(cp, o)
}
