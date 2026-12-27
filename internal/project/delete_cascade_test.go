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

package project

import (
	"strings"
	"testing"

	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

func TestPlanCascadeDeletes_FullStack(t *testing.T) {
	project := types.Project{
		ID:   "prj-test1234",
		Name: "demo",
		Assets: types.ProjectAssets{
			Images: []plan.Image{{Component: plan.ComponentIDName("img-test1234", "bundle")}},
			StateImages: []state.Image{{
				Component: state.ComponentID("img-test1234"),
				Status:    state.ImageStatusReady,
			}},
		},
		Services: []types.Service{{
			ID:    "srv-test1234",
			Plan:  types.ServiceConfig{Name: "api", ImageID: "img-test1234"},
			State: types.ServiceState{Status: state.ServiceStatusActive},
		}},
		Endpoints: []types.Endpoint{{
			ID:    "ept-test1234",
			Plan:  types.EndpointConfig{Name: "public", ServiceID: "srv-test1234"},
			State: state.Endpoint{Status: state.EndpointStatusActive},
		}},
		Keys: []types.Key{{
			ID:    "key-test1234",
			Plan:  types.KeyConfig{Name: "default", EndpointID: "ept-test1234"},
			State: state.Key{Status: state.KeyStatusActive},
		}},
	}

	planned := PlanCascadeDeletes(&project)
	if len(planned) != 5 {
		t.Fatalf("expected 5 planned entries, got %d", len(planned))
	}
	if project.OnDeploy != common.ActionDelete {
		t.Fatal("expected project planned DELETE")
	}
	if project.Keys[0].OnDeploy != common.ActionDelete {
		t.Fatal("expected key planned DELETE")
	}
	if project.Services[0].OnDeploy != common.ActionDelete {
		t.Fatal("expected service planned DELETE")
	}
	if project.Assets.Images[0].OnDeploy != common.ActionDelete {
		t.Fatal("expected image planned DELETE")
	}
	if planned[len(planned)-1].Kind != common.ComponentKindProject {
		t.Fatalf("last planned kind = %q", planned[len(planned)-1].Kind)
	}
}

func TestPlanCascadeDeletes_ProjectOnlyWhenNoDeployedComponents(t *testing.T) {
	project := types.Project{
		ID:   "prj-test1234",
		Name: "demo",
		Assets: types.ProjectAssets{
			Models: []plan.Model{{Component: plan.ComponentID("mdl-test1234")}},
		},
	}

	planned := PlanCascadeDeletes(&project)
	if len(planned) != 1 {
		t.Fatalf("expected project only, got %d planned", len(planned))
	}
	if len(project.Assets.Models) != 1 {
		t.Fatal("expected undeployed plan-only model without pending intent to remain in plan")
	}
	if project.OnDeploy != common.ActionDelete {
		t.Fatal("expected project planned DELETE")
	}
}

func TestPlanCascadeDeletes_FailedFoundationWithResources(t *testing.T) {
	project := types.Project{
		ID:   "prj-test1234",
		Name: "demo",
		Network: &types.Network{
			Plan: types.NetworkConfig{Foundation: types.NetworkFoundationConfig{
				OnDeploy: common.ActionCreate,
				Enabled:  true,
				CIDR:     "10.77.0.0/16",
			}},
			State: types.NetworkState{
				Status: types.NetworkStatusError,
				AWS: &types.NetworkStateAWS{DeployJournal: &state.AWSDeployJournal{
					Operation: state.OperationCreate,
					Status:    state.StatusFailed,
					Resources: map[string]state.AWSDeployResource{
						types.ResourceKeyVPC: {Kind: "vpc", ID: "vpc-partial", Status: state.ResourceStatusPresent},
					},
				}},
			},
		},
	}

	planned := PlanCascadeDeletes(&project)
	if len(planned) != 2 || planned[0].Kind != common.ComponentKindNetwork {
		t.Fatalf("expected partial network + project delete, got %+v", planned)
	}
	if project.Network.Plan.Foundation.OnDeploy != common.ActionDelete || !project.Network.Plan.Foundation.Enabled {
		t.Fatalf("partial network was cleared instead of planned for delete: %+v", project.Network.Plan.Foundation)
	}
}

func TestPlanCascadeDeletes_PreservesPartialEndpointForCloudCleanup(t *testing.T) {
	project := types.Project{
		ID:   "prj-test1234",
		Name: "demo",
		Endpoints: []types.Endpoint{{
			ID:   "ept-test1234",
			Plan: types.EndpointConfig{Name: "public", ServiceID: "srv-test1234"},
			State: state.Endpoint{AWS: &state.EndpointAWS{
				TargetGroupARN:  "arn:aws:elasticloadbalancing:us-west-2:123456789012:targetgroup/test/1",
				ListenerRuleARN: "arn:aws:elasticloadbalancing:us-west-2:123456789012:listener-rule/app/test/1/2/3",
			}},
		}},
	}

	planned := PlanCascadeDeletes(&project)
	if len(planned) != 2 || planned[0].Kind != common.ComponentKindEndpoint {
		t.Fatalf("expected partial endpoint + project delete, got %+v", planned)
	}
	if len(project.Endpoints) != 1 {
		t.Fatal("partial endpoint was removed instead of preserved for delete")
	}
	if project.Endpoints[0].OnDeploy != common.ActionDelete {
		t.Fatalf("partial endpoint on_deploy = %q, want DELETE", project.Endpoints[0].OnDeploy)
	}
	if planned[0].Removed {
		t.Fatal("partial endpoint must not be marked as plan-only removal")
	}
}

func TestPlanCascadeDeletes_RemovesPendingPlanOnlyImage(t *testing.T) {
	project := types.Project{
		ID:   "prj-test1234",
		Name: "demo",
		Assets: types.ProjectAssets{
			Images: []plan.Image{{
				Component: plan.Component{
					ID:       "img-test1234",
					Name:     "bundle",
					OnDeploy: common.ActionCreate,
				},
				ModelID:      "mdl-test1234",
				InstanceType: "g5.xlarge",
			}},
		},
	}

	planned := PlanCascadeDeletes(&project)
	if len(planned) != 2 {
		t.Fatalf("expected image removal + project, got %d planned", len(planned))
	}
	if len(project.Assets.Images) != 0 {
		t.Fatal("expected pending plan-only image removed from plan")
	}
	if !planned[0].Removed {
		t.Fatal("expected image planned entry marked removed")
	}
}

func TestPlanShellForDeletion_RemovesPendingPlanOnlyImage(t *testing.T) {
	project := types.Project{
		ID:   "prj-test1234",
		Name: "demo",
		Assets: types.ProjectAssets{
			Images: []plan.Image{{
				Component: plan.Component{
					ID:       "img-test1234",
					Name:     "bundle",
					OnDeploy: common.ActionCreate,
				},
				ModelID:      "mdl-test1234",
				InstanceType: "g5.xlarge",
			}},
		},
	}

	planned := PlanShellForDeletion(&project)
	if len(planned) != 2 || !planned[0].Removed {
		t.Fatalf("expected removed image + project, got %+v", planned)
	}
	if planned[1].Kind != common.ComponentKindProject {
		t.Fatalf("expected project entry last, got %+v", planned[1])
	}
	if len(project.Assets.Images) != 0 {
		t.Fatal("expected image removed from plan")
	}
	if project.OnDeploy != common.ActionDelete {
		t.Fatal("expected project planned DELETE")
	}
}

func TestPendingOnlyComponents_ImageCreateWithoutState(t *testing.T) {
	project := types.Project{
		Assets: types.ProjectAssets{
			Images: []plan.Image{{
				Component: plan.Component{
					ID:       "img-test1234",
					Name:     "bundle",
					OnDeploy: common.ActionCreate,
				},
			}},
		},
	}
	pending := PendingOnlyComponents(project)
	if len(pending) != 1 || pending[0].Kind != common.ComponentKindImage {
		t.Fatalf("pending = %+v", pending)
	}
}

func TestFormatCascadeConfirmPrompt(t *testing.T) {
	got := FormatCascadeConfirmPrompt("demo", "prj-test1234", 4, nil)
	if !strings.Contains(got, "5 components") {
		t.Fatalf("prompt = %q", got)
	}
	got = FormatCascadeConfirmPrompt("demo", "prj-test1234", 0, nil)
	if !strings.Contains(got, "Are you sure") {
		t.Fatalf("single prompt = %q", got)
	}
	got = FormatCascadeConfirmPrompt("demo", "prj-test1234", 0, []LiveComponent{{
		Kind: common.ComponentKindImage,
		ID:   "img-test1234",
		Name: "bundle",
	}})
	if !strings.Contains(got, "not yet deployed") {
		t.Fatalf("pending note missing: %q", got)
	}
	if !strings.Contains(got, "image: bundle (img-test1234)") {
		t.Fatalf("pending label missing: %q", got)
	}
}

func TestFormatShellDeleteConfirmPrompt(t *testing.T) {
	got := FormatShellDeleteConfirmPrompt("demo", "prj-test1234", []LiveComponent{{
		Kind: common.ComponentKindImage,
		ID:   "img-test1234",
		Name: "tinyllimg",
	}})
	if !strings.Contains(got, "not yet deployed") {
		t.Fatalf("pending note missing: %q", got)
	}
}

func TestFormatCascadePlannedSummary(t *testing.T) {
	summary := FormatCascadePlannedSummary([]CascadePlannedComponent{
		{Kind: common.ComponentKindKey, ID: "key-1", Name: "default"},
		{Kind: common.ComponentKindProject, ID: "prj-1", Name: "demo"},
	})
	if !strings.Contains(summary, "key: default (key-1)") {
		t.Fatalf("summary = %q", summary)
	}
	if strings.Contains(summary, "project:") {
		t.Fatalf("project should be omitted from summary: %q", summary)
	}

	summary = FormatCascadePlannedSummary([]CascadePlannedComponent{
		{Kind: common.ComponentKindImage, ID: "img-1", Name: "bundle", Removed: true},
	})
	if !strings.Contains(summary, "Removed from plan: image: bundle (img-1)") {
		t.Fatalf("removed summary = %q", summary)
	}
}

func TestFormatDeleteBlockedMessage_IncludesCascadeHint(t *testing.T) {
	msg := FormatDeleteBlockedMessage("demo", "prj-test1234", []LiveComponent{{
		Kind: common.ComponentKindService,
		ID:   "srv-test1234",
		Name: "api",
	}}, nil)
	if !strings.Contains(msg, "project delete --cascade") {
		t.Fatalf("missing cascade hint: %q", msg)
	}
}
