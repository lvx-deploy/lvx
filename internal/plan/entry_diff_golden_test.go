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

package plan

import (
	"strings"
	"testing"

	"lvx-deploy/internal/clioutput"
	"lvx-deploy/internal/clioutput/styles"
	"lvx-deploy/internal/planner"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
	plantypes "lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

func TestFormatPlanDiffSection_ImageRebuildFingerprintOnlyOmitsBlock(t *testing.T) {
	planImg := plantypes.Image{
		Component:    plantypes.Component{ID: "img-test1234", Name: "sim", OnDeploy: common.ActionUpdate},
		ModelID:      "mdl-test1234",
		InstanceType: "g5.xlarge",
		Resolved: &plantypes.ImageResolution{
			BundleName:  "sim",
			Fingerprint: "fp-new",
		},
	}
	f := &Formatter{
		entryDiffsEnabled: true,
		sty:               styles.New(false),
		diff: &planner.DiffResult{
			Plan: &types.Project{
				ID: "prj-test",
				Assets: types.ProjectAssets{
					StateImages: []state.Image{{
						Component: state.ComponentID("img-test1234"),
						Status:    state.ImageStatusReady,
						Build: state.ImageBuild{
							Destination: state.ImageDestination{Fingerprint: "fp-old"},
						},
					}},
				},
			},
		},
		operations: []planner.Operation{{
			Number:        1,
			Total:         1,
			Action:        common.ActionStaging,
			ComponentType: common.ComponentKindImage,
			ComponentID:   "img-test1234",
			ComponentName: "sim",
			Component:     planImg,
		}},
	}
	if got := f.formatPlanDiffSection(); got != "" {
		t.Fatalf("fingerprint-only rebuild should omit plan diff block, got:\n%s", got)
	}
}

func TestFormatPlanDiffSection_NetworkFoundationCreateGolden(t *testing.T) {
	net := &types.Network{
		Plan: types.NetworkConfig{
			Foundation: types.NetworkFoundationConfig{
				OnDeploy:  common.ActionCreate,
				Enabled:   false,
				CIDR:      plantypes.DefaultNetworkCIDR,
				ZoneCount: plantypes.DefaultNetworkZoneCount,
			},
		},
	}
	f := &Formatter{
		entryDiffsEnabled: true,
		sty:               styles.New(false),
		diff: &planner.DiffResult{
			Plan: &types.Project{ID: "prj-test", Network: net},
		},
		operations: []planner.Operation{{
			Number:        1,
			Total:         1,
			Action:        common.ActionCreate,
			ComponentType: common.ComponentKindNetwork,
			ComponentID:   planner.NetworkFoundationComponentID,
			ComponentName: "foundation",
			Component:     net,
		}},
	}
	assertPlanDiffSectionGolden(t, "format_plan_diff_network_foundation_create", f)
}

func TestFormatPlanDiffSection_DockerHubCreateGolden(t *testing.T) {
	f := &Formatter{
		entryDiffsEnabled: true,
		sty:               styles.New(false),
		diff: &planner.DiffResult{
			Plan: &types.Project{
				ID: "prj-test",
				Credentials: plantypes.Credentials{
					DockerHub: plantypes.DockerHubCredentials{
						Username: "dockeruser",
						OnDeploy: common.ActionCreate,
					},
				},
			},
		},
		operations: []planner.Operation{{
			Number:        1,
			Total:         1,
			Action:        common.ActionCreate,
			ComponentType: common.ComponentKindCredentials,
			ComponentID:   planner.DockerHubCredentialsComponentID,
			ComponentName: "Docker Hub credentials",
		}},
	}
	assertPlanDiffSectionGolden(t, "format_plan_diff_dockerhub_create", f)
}

func TestFormatPlanDiffSection_DockerHubTokenRefreshGolden(t *testing.T) {
	f := &Formatter{
		entryDiffsEnabled: true,
		sty:               styles.New(false),
		diff: &planner.DiffResult{
			Plan: &types.Project{
				ID: "prj-test",
				Credentials: plantypes.Credentials{
					DockerHub: plantypes.DockerHubCredentials{
						Username: "lucas8811",
						OnDeploy: common.ActionUpdate,
					},
				},
			},
		},
		operations: []planner.Operation{{
			Number:        1,
			Total:         1,
			Action:        common.ActionUpdate,
			ComponentType: common.ComponentKindCredentials,
			ComponentID:   planner.DockerHubCredentialsComponentID,
			ComponentName: "Docker Hub credentials",
		}},
	}
	assertPlanDiffSectionGolden(t, "format_plan_diff_dockerhub_token_refresh", f)
}

func TestFormatPlanDiffSection_ModelStageGolden(t *testing.T) {
	mdl := plantypes.Model{
		Component: plantypes.Component{ID: "mdl-test1234", Name: "weights", OnDeploy: common.ActionStaging},
		Ref:       "Qwen/Qwen-Image-2.1",
	}
	f := &Formatter{
		entryDiffsEnabled: true,
		sty:               styles.New(false),
		diff:              &planner.DiffResult{Plan: &types.Project{ID: "prj-test"}},
		operations: []planner.Operation{{
			Number:        1,
			Total:         1,
			Action:        common.ActionStaging,
			ComponentType: common.ComponentKindModel,
			ComponentID:   mdl.ID,
			ComponentName: mdl.Name,
			Component:     mdl,
		}},
	}
	assertPlanDiffSectionGolden(t, "format_plan_diff_model_stage", f)
}

func TestFormatPlanDiffSection_ServiceCreateGolden(t *testing.T) {
	svc := types.Service{
		ID:       "srv-test0001",
		OnDeploy: common.ActionCreate,
		Plan: types.ServiceConfig{
			Name:    "api",
			ImageID: "img-test0001",
			Scaling: plantypes.ServiceScaling{MinInstances: 1, MaxInstances: 1},
		},
	}
	f := &Formatter{
		entryDiffsEnabled: true,
		sty:               styles.New(false),
		diff:              &planner.DiffResult{Plan: &types.Project{ID: "prj-test"}},
		operations: []planner.Operation{{
			Number:        1,
			Total:         1,
			Action:        common.ActionCreate,
			ComponentType: common.ComponentKindService,
			ComponentID:   svc.ID,
			ComponentName: svc.Plan.Name,
			Component:     svc,
		}},
	}
	assertPlanDiffSectionGolden(t, "format_plan_diff_service_create", f)
}

func TestFormatPlanDiffSection_ServiceUpdateScalingGolden(t *testing.T) {
	svc := types.Service{
		ID:       "srv-test0001",
		OnDeploy: common.ActionUpdate,
		Plan: types.ServiceConfig{
			Name:    "api",
			ImageID: "img-test0001",
			Scaling: plantypes.ServiceScaling{MinInstances: 2, MaxInstances: 4, ConcurrencyTarget: 1.8},
		},
		State: types.ServiceState{
			Status:            state.ServiceStatusActive,
			ReconciledLogging: &state.ServiceReconciledLogging{UsageEnabled: true, UsageRetentionDays: 7},
			ReconciledScaling: &state.ServiceReconciledScaling{
				MinInstances:      1,
				MaxInstances:      1,
				ConcurrencyTarget: 1.8,
			},
		},
	}
	f := &Formatter{
		entryDiffsEnabled: true,
		sty:               styles.New(false),
		diff:              &planner.DiffResult{Plan: &types.Project{ID: "prj-test"}},
		operations: []planner.Operation{{
			Number:        1,
			Total:         1,
			Action:        common.ActionUpdate,
			ComponentType: common.ComponentKindService,
			ComponentID:   svc.ID,
			ComponentName: svc.Plan.Name,
			Component:     svc,
		}},
	}
	assertPlanDiffSectionGolden(t, "format_plan_diff_service_update_scaling", f)
}

func TestFormatPlanDiffSection_NetworkEdgeCreateGolden(t *testing.T) {
	net := &types.Network{
		Plan: types.NetworkConfig{
			Edge: types.NetworkEdgeConfig{
				OnDeploy: common.ActionCreate,
				Enabled:  false,
				WAF: types.NetworkEdgeWAFConfig{
					RateLimitPerFiveMin: 2000,
				},
			},
		},
	}
	f := &Formatter{
		entryDiffsEnabled: true,
		sty:               styles.New(false),
		diff:              &planner.DiffResult{Plan: &types.Project{ID: "prj-test", Network: net}},
		operations: []planner.Operation{{
			Number:        1,
			Total:         1,
			Action:        common.ActionCreate,
			ComponentType: common.ComponentKindNetwork,
			ComponentID:   planner.NetworkEdgeComponentID,
			ComponentName: "edge",
			Component:     net,
		}},
	}
	assertPlanDiffSectionGolden(t, "format_plan_diff_network_edge_create", f)
}

func TestFormatPlanDiffSection_NetworkFoundationUpdateGolden(t *testing.T) {
	net := &types.Network{
		Plan: types.NetworkConfig{
			Foundation: types.NetworkFoundationConfig{
				Enabled:   true,
				CIDR:      plantypes.DefaultNetworkCIDR,
				ZoneCount: 3,
			},
		},
		State: types.NetworkState{
			AWS: &types.NetworkStateAWS{
				Foundation: types.NetworkStateAWSFoundation{
					VPC:     types.NetworkStateAWSVPC{CIDR: plantypes.DefaultNetworkCIDR},
					AZCount: 2,
				},
			},
		},
	}
	stateNet := &types.Network{
		State: types.NetworkState{
			AWS: &types.NetworkStateAWS{
				Foundation: types.NetworkStateAWSFoundation{
					VPC:     types.NetworkStateAWSVPC{CIDR: plantypes.DefaultNetworkCIDR},
					AZCount: 2,
				},
			},
		},
	}
	f := &Formatter{
		entryDiffsEnabled: true,
		sty:               styles.New(false),
		diff: &planner.DiffResult{
			Plan:  &types.Project{ID: "prj-test", Network: net},
			State: &types.Project{ID: "prj-test", Network: stateNet},
		},
		operations: []planner.Operation{{
			Number:        1,
			Total:         1,
			Action:        common.ActionRepair,
			ComponentType: common.ComponentKindNetwork,
			ComponentID:   planner.NetworkFoundationRepairComponentID,
			ComponentName: "foundation",
			Component:     net,
		}},
	}
	assertPlanDiffSectionGolden(t, "format_plan_diff_network_foundation_update", f)
}

func TestFormatPlanDiffSection_ModelDeleteGolden(t *testing.T) {
	mdl := plantypes.Model{
		Component: plantypes.Component{ID: "mdl-test1234", Name: "weights", OnDeploy: common.ActionDelete},
		Ref:       "Qwen/Qwen-Image-2.1",
	}
	f := planDiffFormatter(
		&planner.DiffResult{Plan: &types.Project{ID: "prj-test"}},
		planDiffOp(common.ActionDelete, common.ComponentKindModel, mdl.ID, mdl.Name, mdl),
	)
	assertPlanDiffSectionGolden(t, "format_plan_diff_model_delete", f)
}

func TestFormatPlanDiffSection_ImageBuildCreateGolden(t *testing.T) {
	img := plantypes.Image{
		Component:    plantypes.Component{ID: "img-test1234", Name: "bundle", OnDeploy: common.ActionCreate},
		ModelID:      "mdl-test1234",
		InstanceType: "g5.xlarge",
		Resolved:     &plantypes.ImageResolution{BundleName: "bundle"},
	}
	f := planDiffFormatter(
		&planner.DiffResult{Plan: &types.Project{ID: "prj-test"}},
		planDiffOp(common.ActionStaging, common.ComponentKindImage, img.ID, img.Name, img),
	)
	assertPlanDiffSectionGolden(t, "format_plan_diff_image_build_create", f)
}

func TestFormatPlanDiffSection_ImageDeleteGolden(t *testing.T) {
	img := plantypes.Image{
		Component:    plantypes.Component{ID: "img-test1234", Name: "bundle", OnDeploy: common.ActionDelete},
		ModelID:      "mdl-test1234",
		InstanceType: "g5.xlarge",
		Resolved:     &plantypes.ImageResolution{BundleName: "bundle"},
	}
	f := planDiffFormatter(
		&planner.DiffResult{Plan: &types.Project{ID: "prj-test"}},
		planDiffOp(common.ActionDelete, common.ComponentKindImage, img.ID, img.Name, img),
	)
	assertPlanDiffSectionGolden(t, "format_plan_diff_image_delete", f)
}

func TestFormatPlanDiffSection_ServiceDeleteGolden(t *testing.T) {
	svc := types.Service{
		ID:       "srv-test0001",
		OnDeploy: common.ActionDelete,
		Plan: types.ServiceConfig{
			Name:    "api",
			ImageID: "img-test0001",
			Scaling: plantypes.ServiceScaling{MinInstances: 1, MaxInstances: 1},
		},
	}
	f := planDiffFormatter(
		&planner.DiffResult{Plan: &types.Project{ID: "prj-test"}},
		planDiffOp(common.ActionDelete, common.ComponentKindService, svc.ID, svc.Plan.Name, svc),
	)
	assertPlanDiffSectionGolden(t, "format_plan_diff_service_delete", f)
}

func TestFormatPlanDiffSection_EndpointCreateGolden(t *testing.T) {
	ept := types.Endpoint{
		ID:       "ept-test0001",
		OnDeploy: common.ActionCreate,
		Plan: types.EndpointConfig{
			Name:       "public",
			ServiceID:  "srv-test0001",
			PathPrefix: "/v1",
		},
	}
	f := planDiffFormatter(
		&planner.DiffResult{Plan: &types.Project{ID: "prj-test"}},
		planDiffOp(common.ActionCreate, common.ComponentKindEndpoint, ept.ID, ept.Plan.Name, ept),
	)
	assertPlanDiffSectionGolden(t, "format_plan_diff_endpoint_create", f)
}

func TestFormatPlanDiffSection_EndpointDeleteGolden(t *testing.T) {
	ept := types.Endpoint{
		ID:       "ept-test0001",
		OnDeploy: common.ActionDelete,
		Plan: types.EndpointConfig{
			Name:       "public",
			ServiceID:  "srv-test0001",
			PathPrefix: "/v1",
		},
	}
	f := planDiffFormatter(
		&planner.DiffResult{Plan: &types.Project{ID: "prj-test"}},
		planDiffOp(common.ActionDelete, common.ComponentKindEndpoint, ept.ID, ept.Plan.Name, ept),
	)
	assertPlanDiffSectionGolden(t, "format_plan_diff_endpoint_delete", f)
}

func TestFormatPlanDiffSection_KeyCreateGolden(t *testing.T) {
	key := types.Key{
		ID:       "key-test0001",
		OnDeploy: common.ActionCreate,
		Plan: types.KeyConfig{
			Name:            "api-key",
			EndpointID:      "ept-test0001",
			RateLimitPerMin: 100,
		},
	}
	f := planDiffFormatter(
		&planner.DiffResult{Plan: &types.Project{ID: "prj-test"}},
		planDiffOp(common.ActionCreate, common.ComponentKindKey, key.ID, key.Plan.Name, key),
	)
	assertPlanDiffSectionGolden(t, "format_plan_diff_key_create", f)
}

func TestFormatPlanDiffSection_KeyDeleteGolden(t *testing.T) {
	key := types.Key{
		ID:       "key-test0001",
		OnDeploy: common.ActionDelete,
		Plan: types.KeyConfig{
			Name:            "api-key",
			EndpointID:      "ept-test0001",
			RateLimitPerMin: 100,
		},
	}
	f := planDiffFormatter(
		&planner.DiffResult{Plan: &types.Project{ID: "prj-test"}},
		planDiffOp(common.ActionDelete, common.ComponentKindKey, key.ID, key.Plan.Name, key),
	)
	assertPlanDiffSectionGolden(t, "format_plan_diff_key_delete", f)
}

func TestFormatPlanDiffSection_DockerHubDeleteGolden(t *testing.T) {
	f := planDiffFormatter(
		&planner.DiffResult{Plan: &types.Project{
			ID: "prj-test",
			Credentials: plantypes.Credentials{
				DockerHub: plantypes.DockerHubCredentials{
					Username: "dockeruser",
					OnDeploy: common.ActionDelete,
				},
			},
		}},
		planner.Operation{
			Number: 1, Total: 1,
			Action:        common.ActionDelete,
			ComponentType: common.ComponentKindCredentials,
			ComponentID:   planner.DockerHubCredentialsComponentID,
			ComponentName: "Docker Hub credentials",
		},
	)
	assertPlanDiffSectionGolden(t, "format_plan_diff_dockerhub_delete", f)
}

func TestFormatPlanDiffSection_HuggingFaceCreateGolden(t *testing.T) {
	f := planDiffFormatter(
		&planner.DiffResult{Plan: &types.Project{
			ID: "prj-test",
			Credentials: plantypes.Credentials{
				HuggingFace: plantypes.HuggingFaceCredentials{Enabled: true, OnDeploy: common.ActionCreate},
			},
		}},
		planner.Operation{
			Number: 1, Total: 1,
			Action:        common.ActionCreate,
			ComponentType: common.ComponentKindCredentials,
			ComponentID:   planner.HuggingFaceCredentialsComponentID,
			ComponentName: "Hugging Face credentials",
		},
	)
	assertPlanDiffSectionGolden(t, "format_plan_diff_huggingface_create", f)
}

func TestFormatPlanDiffSection_HuggingFaceDeleteGolden(t *testing.T) {
	f := planDiffFormatter(
		&planner.DiffResult{Plan: &types.Project{
			ID: "prj-test",
			Credentials: plantypes.Credentials{
				HuggingFace: plantypes.HuggingFaceCredentials{Enabled: true, OnDeploy: common.ActionDelete},
			},
		}},
		planner.Operation{
			Number: 1, Total: 1,
			Action:        common.ActionDelete,
			ComponentType: common.ComponentKindCredentials,
			ComponentID:   planner.HuggingFaceCredentialsComponentID,
			ComponentName: "Hugging Face credentials",
		},
	)
	assertPlanDiffSectionGolden(t, "format_plan_diff_huggingface_delete", f)
}

func TestFormatPlanDiffSection_NetworkEdgeDeleteGolden(t *testing.T) {
	net := &types.Network{
		Plan: types.NetworkConfig{
			Edge: types.NetworkEdgeConfig{
				OnDeploy: common.ActionDelete,
				Enabled:  true,
			},
		},
	}
	f := planDiffFormatter(
		&planner.DiffResult{Plan: &types.Project{ID: "prj-test", Network: net}},
		planner.Operation{
			Number: 1, Total: 1,
			Action:        common.ActionDelete,
			ComponentType: common.ComponentKindNetwork,
			ComponentID:   planner.NetworkEdgeComponentID,
			ComponentName: "edge",
			Component:     net,
		},
	)
	assertPlanDiffSectionGolden(t, "format_plan_diff_network_edge_delete", f)
}

func TestFormatPlanDiffSection_NetworkFoundationDeleteGolden(t *testing.T) {
	net := &types.Network{
		Plan: types.NetworkConfig{
			Foundation: types.NetworkFoundationConfig{
				OnDeploy:  common.ActionDelete,
				Enabled:   true,
				CIDR:      plantypes.DefaultNetworkCIDR,
				ZoneCount: plantypes.DefaultNetworkZoneCount,
			},
		},
		State: types.NetworkState{
			Status: state.NetworkStatusFoundationReady,
			AWS: &types.NetworkStateAWS{
				Foundation: types.NetworkStateAWSFoundation{
					Readiness: types.NetworkStateAWSFoundationReadiness{
						PublicRouting: state.PublicRoutingReady,
					},
					VPC:     types.NetworkStateAWSVPC{CIDR: plantypes.DefaultNetworkCIDR, ID: "vpc-1", Status: state.ResourceNodeStatusReady},
					AZCount: plantypes.DefaultNetworkZoneCount,
				},
			},
		},
	}
	f := planDiffFormatter(
		&planner.DiffResult{
			Plan:  &types.Project{ID: "prj-test", Network: net},
			State: &types.Project{ID: "prj-test", Network: net},
		},
		planner.Operation{
			Number: 1, Total: 1,
			Action:        common.ActionDelete,
			ComponentType: common.ComponentKindNetwork,
			ComponentID:   planner.NetworkFoundationComponentID,
			ComponentName: "foundation",
			Component:     net,
		},
	)
	assertPlanDiffSectionGolden(t, "format_plan_diff_network_foundation_delete", f)
}

func TestFormatPlanDiffSection_ProjectShellDeleteGolden(t *testing.T) {
	f := planDiffFormatter(
		&planner.DiffResult{Plan: &types.Project{
			ID:       "prj-test1234",
			Name:     "demo",
			OnDeploy: common.ActionDelete,
		}},
		planner.Operation{
			Number:        1,
			Total:         1,
			Action:        common.ActionDelete,
			ComponentType: common.ComponentKindProject,
			ComponentID:   planner.ProjectComponentID,
			ComponentName: "Project shell",
		},
	)
	assertPlanDiffSectionGolden(t, "format_plan_diff_project_shell_delete", f)
}

func TestFormatPlanDiffSection_ProjectDeleteDeferredGolden(t *testing.T) {
	net := &types.Network{
		Plan: types.NetworkConfig{
			Foundation: types.NetworkFoundationConfig{
				OnDeploy:  common.ActionDelete,
				Enabled:   true,
				CIDR:      plantypes.DefaultNetworkCIDR,
				ZoneCount: plantypes.DefaultNetworkZoneCount,
			},
		},
		State: types.NetworkState{
			Status: state.NetworkStatusFoundationReady,
			AWS: &types.NetworkStateAWS{
				Foundation: types.NetworkStateAWSFoundation{
					Readiness: types.NetworkStateAWSFoundationReadiness{
						PublicRouting: state.PublicRoutingReady,
					},
					VPC:     types.NetworkStateAWSVPC{CIDR: plantypes.DefaultNetworkCIDR, ID: "vpc-1", Status: state.ResourceNodeStatusReady},
					AZCount: plantypes.DefaultNetworkZoneCount,
				},
			},
		},
	}
	f := planDiffFormatter(
		&planner.DiffResult{
			Project: planner.ProjectDiff{DeletePending: true, ToDestroyShell: false},
			Plan: &types.Project{
				ID:       "prj-test1234",
				Name:     "demo",
				OnDeploy: common.ActionDelete,
				Network:  net,
			},
			State: &types.Project{ID: "prj-test1234", Network: net},
		},
		planner.Operation{
			Number:        1,
			Total:         1,
			Action:        common.ActionDelete,
			ComponentType: common.ComponentKindNetwork,
			ComponentID:   planner.NetworkFoundationComponentID,
			ComponentName: "foundation",
			Component:     net,
		},
	)
	assertPlanDiffSectionGolden(t, "format_plan_diff_project_delete_deferred", f)
}

func TestFormatPlanDiffSection_EndpointCreateHTTPSGolden(t *testing.T) {
	ept := types.Endpoint{
		ID:       "ept-test0001",
		OnDeploy: common.ActionCreate,
		Plan: types.EndpointConfig{
			Name:       "api",
			ServiceID:  "srv-test0001",
			Hostname:   "api.example.com",
			PathPrefix: "/v1",
		},
	}
	f := planDiffFormatter(
		&planner.DiffResult{Plan: &types.Project{ID: "prj-test"}},
		planDiffOp(common.ActionCreate, common.ComponentKindEndpoint, ept.ID, ept.Plan.Name, ept),
	)
	assertPlanDiffSectionGolden(t, "format_plan_diff_endpoint_create_https", f)
}

func TestFormatPlanDiffSection_ServiceUpdateConcurrencyGolden(t *testing.T) {
	svc := types.Service{
		ID:       "srv-test0001",
		OnDeploy: common.ActionUpdate,
		Plan: types.ServiceConfig{
			Name:    "api",
			ImageID: "img-test0001",
			Scaling: plantypes.ServiceScaling{MinInstances: 1, MaxInstances: 4, ConcurrencyTarget: 1.2},
		},
		State: types.ServiceState{
			Status:            state.ServiceStatusActive,
			ReconciledLogging: &state.ServiceReconciledLogging{UsageEnabled: true, UsageRetentionDays: 7},
			ReconciledScaling: &state.ServiceReconciledScaling{
				MinInstances:      1,
				MaxInstances:      4,
				ConcurrencyTarget: 1.8,
			},
		},
	}
	f := planDiffFormatter(
		&planner.DiffResult{Plan: &types.Project{ID: "prj-test"}},
		planDiffOp(common.ActionUpdate, common.ComponentKindService, svc.ID, svc.Plan.Name, svc),
	)
	assertPlanDiffSectionGolden(t, "format_plan_diff_service_update_concurrency", f)
}

func planDiffFormatter(diff *planner.DiffResult, op planner.Operation) *Formatter {
	return &Formatter{
		entryDiffsEnabled: true,
		sty:               styles.New(false),
		diff:              diff,
		operations:        []planner.Operation{op},
	}
}

func planDiffOp(action common.Action, kind common.ComponentKind, id, name string, component any) planner.Operation {
	return planner.Operation{
		Number:        1,
		Total:         1,
		Action:        action,
		ComponentType: kind,
		ComponentID:   id,
		ComponentName: name,
		Component:     component,
	}
}

func assertPlanDiffSectionGolden(t *testing.T, name string, f *Formatter) {
	t.Helper()
	got := f.formatPlanDiffSection()
	if got == "" {
		t.Fatalf("formatPlanDiffSection empty for %s", name)
	}
	// Section bodies are embedded in Document.Section; standalone goldens use POSIX trailing newline.
	if !strings.HasSuffix(got, "\n") {
		got += "\n"
	}
	clioutput.AssertGolden(t, name, got)
}
