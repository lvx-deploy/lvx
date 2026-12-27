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

func TestLiveComponents_ServiceBlocksProjectDelete(t *testing.T) {
	project := types.Project{
		Services: []types.Service{{
			ID:    "srv-test1234",
			Plan:  types.ServiceConfig{Name: "api"},
			State: types.ServiceState{Status: state.ServiceStatusActive},
		}},
	}
	blockers := LiveComponents(project)
	if len(blockers) != 1 {
		t.Fatalf("expected 1 blocker, got %d", len(blockers))
	}
	if blockers[0].Kind != common.ComponentKindService {
		t.Fatalf("kind = %q", blockers[0].Kind)
	}
}

func TestLiveComponents_IgnoresPlannedDelete(t *testing.T) {
	project := types.Project{
		Services: []types.Service{{
			ID:       "srv-test1234",
			OnDeploy: common.ActionDelete,
			Plan:     types.ServiceConfig{Name: "api"},
			State:    types.ServiceState{Status: state.ServiceStatusActive},
		}},
	}
	if len(LiveComponents(project)) != 0 {
		t.Fatal("expected no blockers when service already planned DELETE")
	}
}

func TestLiveComponents_PartialEndpointResourceBlocksProjectDelete(t *testing.T) {
	project := types.Project{
		Endpoints: []types.Endpoint{{
			ID:   "ept-test1234",
			Plan: types.EndpointConfig{Name: "public", ServiceID: "srv-test1234"},
			State: state.Endpoint{AWS: &state.EndpointAWS{
				ListenerRuleARN: "arn:aws:elasticloadbalancing:us-west-2:123456789012:listener-rule/app/test/1/2/3",
			}},
		}},
	}

	blockers := LiveComponents(project)
	if len(blockers) != 1 || blockers[0].Kind != common.ComponentKindEndpoint {
		t.Fatalf("expected partial endpoint blocker, got %+v", blockers)
	}
}

func TestCanPlanForDeletion_ClearWhenAllPlannedDelete(t *testing.T) {
	project := types.Project{
		Keys: []types.Key{{
			ID:       "key-test1234",
			OnDeploy: common.ActionDelete,
			Plan:     types.KeyConfig{Name: "default"},
			State:    state.Key{Status: state.KeyStatusActive},
		}},
	}
	ok, blockers := CanPlanForDeletion(project)
	if !ok || len(blockers) != 0 {
		t.Fatalf("CanPlanForDeletion = %v blockers=%d", ok, len(blockers))
	}
}

func TestLiveComponents_OrderedForDeleteCommands(t *testing.T) {
	project := types.Project{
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

	blockers := LiveComponents(project)
	if len(blockers) != 4 {
		t.Fatalf("expected 4 blockers, got %d", len(blockers))
	}
	want := []common.ComponentKind{
		common.ComponentKindKey,
		common.ComponentKindEndpoint,
		common.ComponentKindService,
		common.ComponentKindImage,
	}
	for i, kind := range want {
		if blockers[i].Kind != kind {
			t.Fatalf("blockers[%d] kind = %q, want %q", i, blockers[i].Kind, kind)
		}
	}
}

func TestDeleteCommand_NetworkAndCredentials(t *testing.T) {
	cmd := DeleteCommand(LiveComponent{Kind: common.ComponentKindNetwork, ID: networkFoundationRef, Name: "foundation"})
	if !strings.Contains(cmd, "network foundation delete") {
		t.Fatalf("foundation cmd = %q", cmd)
	}
	cmd = DeleteCommand(LiveComponent{Kind: common.ComponentKindNetwork, ID: networkEdgeRef, Name: "edge"})
	if !strings.Contains(cmd, "network edge delete") {
		t.Fatalf("edge cmd = %q", cmd)
	}
	cmd = DeleteCommand(LiveComponent{Kind: common.ComponentKindCredentials, ID: credentialDockerHubID, Name: "Docker Hub"})
	if !strings.Contains(cmd, "credentials delete dockerhub") {
		t.Fatalf("dockerhub cmd = %q", cmd)
	}
}

func TestPlanForDeletionAndRestore(t *testing.T) {
	planProj := plan.Project{ID: "prj-test1234", Name: "demo"}
	PlanForDeletion(&planProj)
	if planProj.OnDeploy != common.ActionDelete {
		t.Fatal("expected DELETE")
	}
	if !Restore(&planProj) {
		t.Fatal("expected restore true")
	}
	if planProj.OnDeploy != "" {
		t.Fatalf("on_deploy = %q", planProj.OnDeploy)
	}
}

func TestFormatDeleteBlockedMessage_IncludesProjectDelete(t *testing.T) {
	msg := FormatDeleteBlockedMessage("demo", "prj-test1234", []LiveComponent{{
		Kind: common.ComponentKindService,
		ID:   "srv-test1234",
		Name: "api",
	}}, nil)
	if !strings.Contains(msg, "Cannot delete project demo") {
		t.Fatalf("msg = %q", msg)
	}
	if !strings.Contains(msg, "project delete") {
		t.Fatalf("missing project delete command: %q", msg)
	}
	if !strings.Contains(msg, "Remaining components") {
		t.Fatalf("missing remaining components heading: %q", msg)
	}
}
