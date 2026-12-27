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

package repository

import (
	"testing"
	"time"

	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
	plantypes "lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

func TestMergeProjects_EmptyState(t *testing.T) {
	plan := plantypes.Project{
		ID:   "prj-test1234",
		Name: "plan",
		Network: plantypes.Network{
			Foundation: plantypes.NetworkFoundation{
				Cidr:      plantypes.DefaultNetworkCIDR,
				ZoneCount: plantypes.DefaultNetworkZoneCount,
			},
			Edge: plantypes.NetworkEdge{Enabled: true},
		},
	}
	stateProj := state.Project{ID: "prj-test1234", Name: "state"}

	merged, err := MergeProjects(plan, stateProj)
	if err != nil {
		t.Fatalf("MergeProjects: %v", err)
	}

	if merged.Network == nil {
		t.Fatal("expected network in merged project")
	}
	if merged.Network.Plan.Foundation.OnDeploy != "" {
		t.Errorf("expected no inferred on_deploy for new network, got %q", merged.Network.Plan.Foundation.OnDeploy)
	}
	if merged.Network.State.Status != "" {
		t.Errorf("expected empty state for new network, got %q", merged.Network.State.Status)
	}
}

func TestMergeProjects_StateModelsPopulated(t *testing.T) {
	plan := plantypes.Project{
		ID: "prj-test1234",
		Models: []plantypes.Model{
			{Component: plantypes.Component{ID: "mdl-1", Name: "alpha"}, Ref: "org/model-a"},
		},
	}
	stateProj := state.Project{
		ID: "prj-test1234",
		Models: []state.Model{
			{Component: state.ComponentIDName("mdl-1", "alpha"), Status: state.ModelStatusReady},
			{Component: state.ComponentIDName("mdl-2", "beta"), Status: state.ModelStatusReady},
		},
	}

	merged, err := MergeProjects(plan, stateProj)
	if err != nil {
		t.Fatalf("MergeProjects: %v", err)
	}

	if len(merged.Assets.StateModels) != 2 {
		t.Fatalf("expected 2 state models, got %d", len(merged.Assets.StateModels))
	}
	if len(merged.Assets.Models) != 1 {
		t.Fatalf("expected 1 plan model (no synthetic delete for state-only), got %d", len(merged.Assets.Models))
	}
	if merged.Assets.Models[0].ID != "mdl-1" {
		t.Errorf("expected plan model mdl-1, got %+v", merged.Assets.Models[0])
	}
}

func TestStateProjectFromProjectRetainsStateOnlyAssets(t *testing.T) {
	observed := state.Project{
		ID:     "prj-test1234",
		Models: []state.Model{{Component: state.ComponentIDName("mdl-only", "model"), Status: state.ModelStatusReady}},
		Images: []state.Image{{Component: state.ComponentIDName("img-only", "image"), Status: state.ImageStatusReady}},
	}
	runtime := RuntimeFromState(observed)
	got := StateProjectFromProject(runtime)
	if len(got.Models) != 1 || got.Models[0].ID != "mdl-only" || len(got.Images) != 1 || got.Images[0].ID != "img-only" {
		t.Fatalf("round trip lost state-only assets: models=%+v images=%+v", got.Models, got.Images)
	}
}

func TestMergeProjects_InfersFoundationUpdateOnZoneExpansion(t *testing.T) {
	enabled := true
	plan := plantypes.Project{
		ID: "prj-test1234",
		Network: plantypes.Network{
			Foundation: plantypes.NetworkFoundation{
				Cidr:      plantypes.DefaultNetworkCIDR,
				ZoneCount: 3,
				Enabled:   &enabled,
			},
			Edge: plantypes.NetworkEdge{Enabled: false},
		},
	}
	stateProj := state.Project{
		ID: "prj-test1234",
		Network: state.Network{
			Status: state.NetworkStatusFoundationReady,
			AWS: &state.NetworkAWS{
				Foundation: state.NetworkAWSFoundation{AZCount: 2},
			},
		},
	}

	merged, err := MergeProjects(plan, stateProj)
	if err != nil {
		t.Fatalf("MergeProjects: %v", err)
	}
	if merged.Network.Plan.Foundation.OnDeploy != common.ActionUpdate {
		t.Fatalf("expected inferred foundation UPDATE, got %q", merged.Network.Plan.Foundation.OnDeploy)
	}
}

func TestMergeProjects_NetworkFoundationOnDeployPreserved(t *testing.T) {
	plan := plantypes.Project{
		ID: "prj-test1234",
		Network: plantypes.Network{
			Foundation: plantypes.NetworkFoundation{
				OnDeploy: common.ActionUpdate,
				Cidr:     plantypes.DefaultNetworkCIDR,
			},
			Edge: plantypes.NetworkEdge{Enabled: true},
		},
	}
	stateProj := state.Project{
		ID: "prj-test1234",
		Network: state.Network{
			Status: state.NetworkStatusReady,
		},
	}

	merged, err := MergeProjects(plan, stateProj)
	if err != nil {
		t.Fatalf("MergeProjects: %v", err)
	}

	if merged.Network == nil {
		t.Fatal("expected network in merged project")
	}
	if merged.Network.Plan.Foundation.OnDeploy != common.ActionUpdate {
		t.Errorf("expected UPDATE on_deploy, got %q", merged.Network.Plan.Foundation.OnDeploy)
	}
}

func TestMergeProjects_NetworkEdgeExplicitEnabled(t *testing.T) {
	plan := plantypes.Project{
		ID: "prj-test1234",
		Network: plantypes.Network{
			Foundation: plantypes.NetworkFoundation{
				Cidr:      plantypes.DefaultNetworkCIDR,
				ZoneCount: plantypes.DefaultNetworkZoneCount,
			},
			Edge: plantypes.NetworkEdge{Enabled: true},
		},
	}
	stateProj := state.Project{ID: "prj-test1234"}

	merged, err := MergeProjects(plan, stateProj)
	if err != nil {
		t.Fatalf("MergeProjects: %v", err)
	}
	if merged.Network == nil {
		t.Fatal("expected network")
	}
	if !merged.Network.Plan.Edge.Enabled {
		t.Fatal("expected edge enabled from plan")
	}
}

func TestPlanFromRuntime_NetworkEdgePersisted(t *testing.T) {
	merged := types.Project{
		Network: &types.Network{
			Plan: types.NetworkConfig{
				Foundation: types.NetworkFoundationConfig{
					CIDR:      plantypes.DefaultNetworkCIDR,
					ZoneCount: 2,
				},
				Edge: types.NetworkEdgeConfig{Enabled: false},
			},
		},
	}
	planProj := PlanFromRuntime(merged)
	if planProj.Network.Edge.Enabled {
		t.Fatal("expected edge disabled in plan")
	}
	if planProj.Network.Edge.Egress.NAT.Mode != string(common.NATModeSingle) {
		t.Fatalf("expected default nat mode single, got %q", planProj.Network.Edge.Egress.NAT.Mode)
	}
}

func TestPlanFromRuntime_NetworkFoundationDisabledPreservesConfig(t *testing.T) {
	merged := types.Project{
		Network: &types.Network{
			Plan: types.NetworkConfig{
				Foundation: types.NetworkFoundationConfig{
					Enabled:   false,
					CIDR:      "10.77.0.0/16",
					ZoneCount: 2,
				},
				Edge: types.NetworkEdgeConfig{Enabled: false},
			},
		},
	}
	planProj := PlanFromRuntime(merged)
	if planProj.Network.FoundationEnabled() {
		t.Fatal("expected foundation disabled in plan")
	}
	if planProj.Network.Foundation.Cidr != "10.77.0.0/16" {
		t.Fatalf("cidr = %q, want 10.77.0.0/16", planProj.Network.Foundation.Cidr)
	}
	if planProj.Network.Foundation.ZoneCount != 2 {
		t.Fatalf("zone_count = %d, want 2", planProj.Network.Foundation.ZoneCount)
	}
}

func TestPlanFromRuntime_EmptyNetworkBlocksAlwaysPresent(t *testing.T) {
	planProj := PlanFromRuntime(types.Project{})
	if planProj.Network.Foundation.Cidr != "" || planProj.Network.Foundation.ZoneCount != 0 {
		t.Fatalf("expected empty foundation, got %+v", planProj.Network.Foundation)
	}
	if planProj.Network.Edge.Enabled {
		t.Fatal("expected empty edge enabled=false")
	}
}

func TestPlanFromRuntime_EmptyCredentialsBlocksAlwaysPresent(t *testing.T) {
	planProj := PlanFromRuntime(types.Project{})
	if planProj.Credentials.DockerHub.Configured() {
		t.Fatal("expected empty docker_hub block")
	}
	if planProj.Credentials.HuggingFace.Configured() {
		t.Fatal("expected empty hugging_face block")
	}
}

func TestMergeProjects_DoesNotInferHuggingFaceIntentFromState(t *testing.T) {
	merged, err := MergeProjects(plantypes.Project{}, state.Project{
		Provider: state.ProjectProvider{AWS: &state.ProviderAWS{Secrets: state.ProviderSecrets{
			HuggingFace: state.HuggingFaceSecret{CredentialsSecretARN: "arn:hf"},
		}}},
	})
	if err != nil {
		t.Fatalf("merge: %v", err)
	}
	if merged.Credentials.HuggingFace.Enabled || merged.Credentials.HuggingFace.Configured() {
		t.Fatalf("hugging_face = %+v, expected plan intent to stay empty", merged.Credentials.HuggingFace)
	}
	if got := PlanFromRuntime(merged).Credentials.HuggingFace; got.Enabled || got.OnDeploy != "" {
		t.Fatalf("persisted hugging_face = %+v, expected empty plan intent", got)
	}
}

func TestMergeProjects_ServiceAssetsBound(t *testing.T) {
	now := time.Now().UTC()
	plan := plantypes.Project{
		ID: "prj-test1234",
		Models: []plantypes.Model{{
			Component: plantypes.ComponentID("mdl-abc12345"),
			Ref:       "org/model",
			Resolved: &plantypes.ModelResolution{
				Source: common.ModelSource{
					Type: common.ModelSourceTypeHuggingFace,
					HuggingFace: &common.ModelSourceHuggingFace{
						RepoID:   "org/model",
						Revision: "abc123",
					},
				},
				ResolvedAt: now,
			},
		}},
		Services: []plantypes.Service{{
			Component:    plantypes.ComponentIDName("srv-test1234", "api"),
			ImageID:      "img-test1234",
			InstanceType: "g5.xlarge",
			Architecture: "x86_64",
			Accelerator:  plantypes.ImageAcceleratorNVIDIA,
			Scaling:      plantypes.ServiceScaling{MinInstances: 1, MaxInstances: 1},
		}},
		Images: []plantypes.Image{{
			Component:    plantypes.ComponentIDName("img-test1234", "test-image"),
			ModelID:      "mdl-abc12345",
			InstanceType: "g5.xlarge",
			Resolved: &plantypes.ImageResolution{
				Model: plantypes.ImageModelSnapshot{
					Source: common.ModelSource{
						Type: common.ModelSourceTypeHuggingFace,
						HuggingFace: &common.ModelSourceHuggingFace{
							RepoID:   "org/model",
							Revision: "abc123",
						},
					},
					Ref: "org/model",
				},
				Runtime: plantypes.ImageRuntimeSnapshot{
					Type: plantypes.RuntimeTypeVLLM,
					Tag:  "v0.24.0",
				},
				Fingerprint: "sha256:abc",
			},
		}},
	}
	stateProj := state.Project{
		ID: "prj-test1234",
		Images: []state.Image{{
			Component: state.ComponentID("img-test1234"),
			Status:    state.ImageStatusReady,
			Build: state.ImageBuild{
				Destination: state.ImageDestination{
					AMIID:       "ami-0123456789abcdef0",
					Fingerprint: "sha256:abc",
				},
			},
		}},
	}

	merged, err := MergeProjects(plan, stateProj)
	if err != nil {
		t.Fatalf("MergeProjects: %v", err)
	}
	if len(merged.Services) != 1 {
		t.Fatalf("expected 1 service, got %d", len(merged.Services))
	}
	srv := merged.Services[0]
	if srv.Plan.ImageID != "img-test1234" {
		t.Errorf("image_id = %q", srv.Plan.ImageID)
	}
	if srv.BoundImage.AMIID != "ami-0123456789abcdef0" {
		t.Errorf("bound AMI = %q", srv.BoundImage.AMIID)
	}
	if srv.BoundImage.InstanceType != "g5.xlarge" {
		t.Errorf("instance type = %q", srv.BoundImage.InstanceType)
	}
	if srv.Plan.Architecture != "x86_64" || srv.Plan.Accelerator != plantypes.ImageAcceleratorNVIDIA {
		t.Fatalf("service instance snapshot = architecture %q accelerator %q", srv.Plan.Architecture, srv.Plan.Accelerator)
	}
	roundtrip := PlanFromRuntime(merged)
	if len(roundtrip.Services) != 1 || roundtrip.Services[0].Architecture != "x86_64" || roundtrip.Services[0].Accelerator != plantypes.ImageAcceleratorNVIDIA {
		t.Fatalf("roundtrip service = %+v", roundtrip.Services)
	}
}

func TestMergeProjects_EndpointAuthRoundtrip(t *testing.T) {
	plan := plantypes.Project{
		ID: "prj-test1234",
		Endpoints: []plantypes.Endpoint{
			{
				Component:             plantypes.Component{ID: "ept-1", Name: "api"},
				ServiceID:             "srv-1",
				PathPrefix:            "/",
				RequireAuth:           new(false),
				PublicRateLimitPerMin: 42,
			},
			{
				Component:  plantypes.Component{ID: "ept-2", Name: "secure"},
				ServiceID:  "srv-1",
				PathPrefix: "/v1",
			},
		},
	}
	stateProj := state.Project{ID: "prj-test1234"}

	merged, err := MergeProjects(plan, stateProj)
	if err != nil {
		t.Fatalf("MergeProjects: %v", err)
	}
	if len(merged.Endpoints) != 2 {
		t.Fatalf("expected 2 endpoints, got %d", len(merged.Endpoints))
	}
	if merged.Endpoints[0].RequiresAuth() {
		t.Fatal("ept-1 should allow anonymous access after merge")
	}
	if !merged.Endpoints[1].RequiresAuth() {
		t.Fatal("ept-2 should require authentication by default after merge")
	}
	if merged.Endpoints[0].Plan.PublicRateLimitPerMin != 42 {
		t.Fatalf("PublicRateLimitPerMin = %d", merged.Endpoints[0].Plan.PublicRateLimitPerMin)
	}
	if merged.Endpoints[0].RequiresAuth() {
		t.Fatal("public endpoint must not RequireAuth")
	}
	if !merged.Endpoints[1].RequiresAuth() {
		t.Fatal("default endpoint must RequireAuth")
	}

	back := PlanFromRuntime(merged)
	if len(back.Endpoints) != 2 {
		t.Fatalf("PlanFromRuntime endpoints = %d", len(back.Endpoints))
	}
	if back.Endpoints[0].RequiresAuth() {
		t.Fatal("anonymous access must survive PlanFromRuntime")
	}
	if back.Endpoints[0].PublicRateLimitPerMin != 42 {
		t.Fatalf("PublicRateLimitPerMin = %d", back.Endpoints[0].PublicRateLimitPerMin)
	}
	if !back.Endpoints[1].RequiresAuth() {
		t.Fatal("default endpoint must require authentication")
	}
}

func TestMergeProjects_ProjectOnDeployPreserved(t *testing.T) {
	plan := plantypes.Project{
		ID:       "prj-test1234",
		OnDeploy: common.ActionDelete,
		Name:     "demo",
	}
	stateProj := state.Project{ID: "prj-test1234", Name: "demo"}

	merged, err := MergeProjects(plan, stateProj)
	if err != nil {
		t.Fatalf("MergeProjects: %v", err)
	}
	if merged.OnDeploy != common.ActionDelete {
		t.Fatalf("OnDeploy = %q, want DELETE", merged.OnDeploy)
	}

	back := PlanFromRuntime(merged)
	if back.OnDeploy != common.ActionDelete {
		t.Fatalf("PlanFromRuntime OnDeploy = %q, want DELETE", back.OnDeploy)
	}
}

func TestWAFChatBodyPolicyPlanRoundTrip(t *testing.T) {
	desired := plantypes.Project{ID: "prj-test1234", Network: plantypes.Network{
		Foundation: plantypes.NetworkFoundation{Cidr: plantypes.DefaultNetworkCIDR, ZoneCount: 2},
		Edge:       plantypes.NetworkEdge{Enabled: true, WAF: plantypes.NetworkEdgeWAF{Enabled: true, RateLimitPerFiveMin: 5000, ChatBodySizePolicy: "count"}},
	}}
	merged, err := MergeProjects(desired, state.Project{ID: desired.ID})
	if err != nil {
		t.Fatal(err)
	}
	got := PlanFromRuntime(merged).Network.Edge.WAF
	if got.ChatBodySizePolicy != "count" || got.RateLimitPerFiveMin != 5000 {
		t.Fatalf("round trip lost WAF policy: %+v", got)
	}
}
