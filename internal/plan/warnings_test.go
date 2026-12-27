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

	"lvx-deploy/internal/clioutput/styles"
	"lvx-deploy/internal/deploypolicy"
	"lvx-deploy/internal/ec2quota"
	"lvx-deploy/internal/planner"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

func testPlanNetworkFoundation(enabled bool, onDeploy common.Action) *types.Network {
	return &types.Network{
		Plan: types.NetworkConfig{
			Foundation: types.NetworkFoundationConfig{
				OnDeploy:  onDeploy,
				Enabled:   enabled,
				CIDR:      plan.DefaultNetworkCIDR,
				ZoneCount: plan.DefaultNetworkZoneCount,
			},
		},
	}
}

func testPlanNetworkEdge(enabled bool) *types.Network {
	return &types.Network{
		Plan: types.NetworkConfig{
			Foundation: types.NetworkFoundationConfig{
				Enabled:   true,
				CIDR:      plan.DefaultNetworkCIDR,
				ZoneCount: plan.DefaultNetworkZoneCount,
			},
			Edge: types.NetworkEdgeConfig{Enabled: enabled},
		},
	}
}

func TestFormatNetworkEdgeNotConfiguredWarning(t *testing.T) {
	f := &Formatter{
		diff: &planner.DiffResult{
			Plan: &types.Project{
				ID:      "prj-test",
				Name:    "demo",
				Network: testPlanNetworkEdge(false),
				Services: []types.Service{{
					ID:       "srv-test1234",
					Plan:     types.ServiceConfig{Name: "api"},
					OnDeploy: common.ActionCreate,
				}},
			},
			State: &types.Project{ID: "prj-test"},
			Services: planner.ServiceDiff{
				ToCreate: []types.Service{{
					ID:   "srv-test1234",
					Plan: types.ServiceConfig{Name: "api"},
				}},
			},
		},
		sty: styles.New(false),
	}

	got := f.Format()
	if !strings.Contains(got, "No network edge configured") {
		t.Fatalf("expected network edge warning:\n%s", got)
	}
	if !strings.Contains(got, "lvx network edge add") {
		t.Fatalf("expected edge add hint:\n%s", got)
	}
	if !strings.Contains(got, "<!>") {
		t.Fatalf("expected warn glyph:\n%s", got)
	}
}

func TestFormatNetworkEdgeWarningSkippedWhenEdgeWillBeCreated(t *testing.T) {
	net := testPlanNetworkEdge(true)
	f := &Formatter{
		diff: &planner.DiffResult{
			Plan: &types.Project{
				ID:      "prj-test",
				Network: net,
				Services: []types.Service{{
					ID:       "srv-test1234",
					Plan:     types.ServiceConfig{Name: "api"},
					OnDeploy: common.ActionCreate,
				}},
			},
			State: &types.Project{
				ID:      "prj-test",
				Network: testStateNetworkFoundationReady(),
			},
			Network: planner.NetworkDiff{
				ToCreateEdge: net,
			},
			Services: planner.ServiceDiff{
				ToCreate: []types.Service{{
					ID:   "srv-test1234",
					Plan: types.ServiceConfig{Name: "api"},
				}},
			},
		},
		sty: styles.New(false),
	}

	got := f.Format()
	if strings.Contains(got, "Network edge is not configured") {
		t.Fatalf("unexpected network edge warning when edge create is planned:\n%s", got)
	}
	if err := DeployBlockerError(deploypolicy.Assess(f.diff, f.quotaShortfalls)); err != nil {
		t.Fatalf("expected no deploy blocker, got %v", err)
	}
}

func TestFormatNetworkEdgeWarningSkippedForServiceDeleteOnly(t *testing.T) {
	f := &Formatter{
		diff: &planner.DiffResult{
			Plan: &types.Project{
				ID:      "prj-test",
				Network: testPlanNetworkEdge(false),
			},
			State: &types.Project{ID: "prj-test"},
			Services: planner.ServiceDiff{
				ToDestroy: []types.Service{{
					ID:   "srv-test1234",
					Plan: types.ServiceConfig{Name: "api"},
				}},
			},
		},
		sty: styles.New(false),
	}

	got := f.Format()
	if strings.Contains(got, "Network edge is not configured") {
		t.Fatalf("unexpected warning for service delete only:\n%s", got)
	}
}

func TestDeployBlockerErrorSkippedForScaleToZeroWithEdgeDelete(t *testing.T) {
	rec := &state.ServiceReconciledScaling{MinInstances: 1, MaxInstances: 1}
	f := &Formatter{
		diff: &planner.DiffResult{
			Plan: &types.Project{
				Network: testPlanNetworkEdge(false),
			},
			Network: planner.NetworkDiff{
				ToDeleteEdge: testPlanNetworkEdge(true),
			},
			Services: planner.ServiceDiff{
				ToUpdate: []types.Service{{
					ID:       "srv-test1234",
					OnDeploy: common.ActionUpdate,
					Plan: types.ServiceConfig{
						Scaling: plan.ServiceScaling{MinInstances: 0, MaxInstances: 0},
					},
					State: types.ServiceState{
						Status:            state.ServiceStatusActive,
						ReconciledScaling: rec,
					},
				}},
			},
		},
	}

	if err := DeployBlockerError(deploypolicy.Assess(f.diff, f.quotaShortfalls)); err != nil {
		t.Fatalf("expected no deploy blocker for scale-to-zero with edge delete, got %v", err)
	}
	warnings := f.networkEdgeDeployWarningLines(deploypolicy.Assess(f.diff, nil))
	for _, line := range warnings {
		if strings.Contains(line, "No network edge configured") {
			t.Fatalf("unexpected edge warning: %s", line)
		}
	}
}

func TestFormatNetworkFoundationNotEnabledWarning(t *testing.T) {
	f := &Formatter{
		diff: &planner.DiffResult{
			Plan: &types.Project{
				ID:      "prj-test",
				Name:    "demo",
				Network: testPlanNetworkFoundation(false, ""),
			},
			State: &types.Project{ID: "prj-test"},
			Models: planner.ModelDiff{
				ToStage: []plan.Model{{Component: plan.Component{ID: "mdl-test1234", Name: "q1gb"}}},
			},
		},
		sty: styles.New(false),
	}

	got := f.Format()
	if !strings.Contains(got, "No network foundation enabled") {
		t.Fatalf("expected foundation warning:\n%s", got)
	}
	if !strings.Contains(got, "lvx network foundation add") {
		t.Fatalf("expected foundation add hint:\n%s", got)
	}
	if !strings.Contains(got, "<!>") {
		t.Fatalf("expected warn glyph:\n%s", got)
	}
}

func TestDeployBlockerErrorQuotaShortfall(t *testing.T) {
	f := &Formatter{
		quotaShortfalls: []ec2quota.FamilyResult{{
			Family:  ec2quota.FamilyGVT,
			Region:  "us-west-1",
			Applied: 0,
			Needed:  12,
			Short:   true,
		}},
	}
	err := DeployBlockerError(deploypolicy.Assess(f.diff, f.quotaShortfalls))
	if err == nil {
		t.Fatal("expected deploy blocker error")
	}
	if !strings.Contains(err.Error(), "G and VT") {
		t.Fatalf("unexpected error: %v", err)
	}
	if !strings.Contains(err.Error(), "servicequotas") {
		t.Fatalf("expected console URL: %v", err)
	}
}

func TestFormatWarningsQuotaShortfall(t *testing.T) {
	f := &Formatter{
		sty: styles.New(false),
		quotaShortfalls: []ec2quota.FamilyResult{{
			Family:  ec2quota.FamilyGVT,
			Region:  "us-west-1",
			Applied: 0,
			Needed:  12,
			Short:   true,
			DetailLines: []string{
				"3 image builds × g4dn.xlarge (4 vCPUs), launched together",
			},
		}},
	}
	got := f.formatWarningsBody()
	if !strings.Contains(got, "<!>") {
		t.Fatalf("expected warn glyph:\n%s", got)
	}
	if strings.Count(got, "<!>") != 1 {
		t.Fatalf("expected single warn glyph:\n%s", got)
	}
	if !strings.Contains(got, "Running On-Demand G and VT instances (us-west-1)") {
		t.Fatalf("expected quota name in lead line:\n%s", got)
	}
	if !strings.Contains(got, "launched together.") {
		t.Fatalf("expected detail on lead line:\n%s", got)
	}
	if !strings.Contains(got, "Submit a request or view the status of your requests here:") {
		t.Fatalf("expected Service Quotas link line:\n%s", got)
	}
	if strings.Count(got, "<!>") != 1 {
		t.Fatalf("expected single warn glyph on lead line only:\n%s", got)
	}
}

func TestDeployBlockerErrorNetworkFoundationNotEnabled(t *testing.T) {
	f := &Formatter{
		diff: &planner.DiffResult{
			Plan: &types.Project{
				Network: testPlanNetworkFoundation(false, ""),
			},
			Models: planner.ModelDiff{
				ToStage: []plan.Model{{Component: plan.Component{ID: "mdl-test1234"}}},
			},
		},
	}

	err := DeployBlockerError(deploypolicy.Assess(f.diff, f.quotaShortfalls))
	if err == nil {
		t.Fatal("expected deploy blocker error")
	}
	if !strings.Contains(err.Error(), "network foundation is not enabled") {
		t.Fatalf("unexpected error: %v", err)
	}
	if !strings.Contains(err.Error(), "before staging models") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestDeployBlockerErrorNetworkFoundationNotEnabledForImageBuild(t *testing.T) {
	f := &Formatter{
		diff: &planner.DiffResult{
			Plan: &types.Project{
				Network: testPlanNetworkFoundation(false, ""),
			},
			Images: planner.ImageDiff{
				ToBuild: []plan.Image{{Component: plan.Component{ID: "img-test1234"}}},
			},
		},
	}

	err := DeployBlockerError(deploypolicy.Assess(f.diff, f.quotaShortfalls))
	if err == nil || !strings.Contains(err.Error(), "before building images") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestDeployBlockerErrorSkippedWhenFoundationWillBeCreated(t *testing.T) {
	f := &Formatter{
		diff: &planner.DiffResult{
			Plan: &types.Project{
				Network: testPlanNetworkFoundation(false, common.ActionCreate),
			},
			Models: planner.ModelDiff{
				ToStage: []plan.Model{{Component: plan.Component{ID: "mdl-test1234"}}},
			},
		},
	}

	if err := DeployBlockerError(deploypolicy.Assess(f.diff, f.quotaShortfalls)); err != nil {
		t.Fatalf("expected no blocker while foundation create is pending, got %v", err)
	}
}

func TestDeployBlockerErrorNetworkFoundationDeleteBlocksStaging(t *testing.T) {
	f := &Formatter{
		diff: &planner.DiffResult{
			Plan: &types.Project{
				Network: testPlanNetworkFoundation(true, common.ActionDelete),
			},
			Models: planner.ModelDiff{
				ToStage: []plan.Model{{Component: plan.Component{ID: "mdl-test1234"}}},
			},
		},
	}

	err := DeployBlockerError(deploypolicy.Assess(f.diff, f.quotaShortfalls))
	if err == nil || !strings.Contains(err.Error(), "planned for deletion") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestDeployBlockerErrorNetworkEdgeNotConfigured(t *testing.T) {
	f := &Formatter{
		diff: &planner.DiffResult{
			Plan: &types.Project{
				Network: testPlanNetworkEdge(false),
			},
			Services: planner.ServiceDiff{
				ToCreate: []types.Service{{ID: "srv-test1234"}},
			},
		},
	}

	err := DeployBlockerError(deploypolicy.Assess(f.diff, f.quotaShortfalls))
	if err == nil {
		t.Fatal("expected deploy blocker error")
	}
	if !strings.Contains(err.Error(), "network edge is not configured") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestFormatNetworkEdgeNotReadyWarning(t *testing.T) {
	net := testPlanNetworkEdge(true)
	f := &Formatter{
		diff: &planner.DiffResult{
			Plan: &types.Project{
				ID:      "prj-test",
				Network: net,
			},
			State: &types.Project{
				ID:      "prj-test",
				Network: testStateNetworkFoundationReady(),
			},
			Endpoints: planner.EndpointDiff{
				ToCreate: []types.Endpoint{{
					ID:   "ept-test1234",
					Plan: types.EndpointConfig{Name: "public"},
				}},
			},
		},
		sty: styles.New(false),
	}

	got := f.Format()
	if !strings.Contains(got, "Network edge is not ready") {
		t.Fatalf("expected not-ready warning:\n%s", got)
	}
}

func TestFormatDockerHubWarningWhenImageBuildPlannedNoCredentials(t *testing.T) {
	t.Setenv("DOCKER_HUB_TOKEN", "")

	f := &Formatter{
		diff: &planner.DiffResult{
			Plan: &types.Project{
				ID:   "prj-test",
				Name: "demo",
			},
			State: &types.Project{ID: "prj-test"},
			Images: planner.ImageDiff{
				ToBuild: []plan.Image{{Component: plan.Component{ID: "img-test1234"}}},
			},
		},
		sty: styles.New(false),
	}

	got := f.Format()
	if !strings.Contains(got, "Docker Hub credentials are required for image builds") {
		t.Fatalf("expected Docker Hub image build warning:\n%s", got)
	}
	if !strings.Contains(got, "lvx credentials add dockerhub") {
		t.Fatalf("expected credentials add hint:\n%s", got)
	}
	if !strings.Contains(got, "DOCKER_HUB_TOKEN") {
		t.Fatalf("expected token env var hint:\n%s", got)
	}
}

func TestFormatDockerHubWarningWhenImageBuildPlannedMissingToken(t *testing.T) {
	t.Setenv("DOCKER_HUB_TOKEN", "")

	planProj := &types.Project{ID: "prj-test", Name: "demo"}
	planProj.Credentials.DockerHub.Username = "docker-user"
	f := &Formatter{
		diff: &planner.DiffResult{
			Plan:  planProj,
			State: &types.Project{ID: "prj-test"},
			Images: planner.ImageDiff{
				ToBuild: []plan.Image{{Component: plan.Component{ID: "img-test1234"}}},
			},
		},
		sty: styles.New(false),
	}

	got := f.Format()
	if !strings.Contains(got, "DOCKER_HUB_TOKEN is not set") {
		t.Fatalf("expected missing token warning:\n%s", got)
	}
	if strings.Contains(got, "lvx credentials add dockerhub") {
		t.Fatalf("unexpected credentials add hint when username is set:\n%s", got)
	}
}

func TestFormatDockerHubWarningSkippedWhenSecretInState(t *testing.T) {
	t.Setenv("DOCKER_HUB_TOKEN", "")

	f := &Formatter{
		diff: &planner.DiffResult{
			Plan: &types.Project{ID: "prj-test", Name: "demo"},
			State: &types.Project{
				ID: "prj-test",
				StateProvider: state.ProjectProvider{
					AWS: &state.ProviderAWS{
						Secrets: state.ProviderSecrets{
							DockerHub: state.DockerHubSecret{
								CredentialsSecretARN: "arn:aws:secretsmanager:us-west-2:111:secret:docker",
							},
						},
					},
				},
			},
			Images: planner.ImageDiff{
				ToBuild: []plan.Image{{Component: plan.Component{ID: "img-test1234"}}},
			},
		},
		sty: styles.New(false),
	}

	got := f.Format()
	if strings.Contains(got, "Docker Hub credentials are required for image builds") {
		t.Fatalf("expected no Docker Hub warning when secret ARN is in state:\n%s", got)
	}
}

func TestFormatHuggingFaceWarningWhenModelStagingPlanned(t *testing.T) {
	t.Setenv("HUGGING_FACE_TOKEN", "")

	planProj := &types.Project{ID: "prj-test", Name: "demo"}
	planProj.Credentials.HuggingFace.OnDeploy = common.ActionCreate
	planProj.Credentials.HuggingFace.Enabled = true

	f := &Formatter{
		diff: &planner.DiffResult{
			Plan:  planProj,
			State: &types.Project{ID: "prj-test"},
			Models: planner.ModelDiff{
				ToStage: []plan.Model{{Component: plan.Component{ID: "mdl-test1234"}}},
			},
		},
		sty: styles.New(false),
	}

	got := f.Format()
	if !strings.Contains(got, "Hugging Face authentication is enabled") {
		t.Fatalf("expected Hugging Face warning:\n%s", got)
	}
	if !strings.Contains(got, "HUGGING_FACE_TOKEN") {
		t.Fatalf("expected HF token env var hint:\n%s", got)
	}
}

func TestFormatProjectDeleteSuppressedForwardWorkWarning(t *testing.T) {
	f := &Formatter{
		diff: &planner.DiffResult{
			Project: planner.ProjectDiff{
				DeletePending:         true,
				SuppressedForwardWork: true,
			},
		},
		sty: styles.New(false),
	}
	got := f.formatWarningsBody()
	if !strings.Contains(got, "will not be created or changed") {
		t.Fatalf("expected suppressed forward work warning, got:\n%s", got)
	}
	if !strings.Contains(got, "lvx project restore") {
		t.Fatalf("expected restore hint, got:\n%s", got)
	}
}

func testStateNetworkFoundationReady() *types.Network {
	return &types.Network{
		State: types.NetworkState{
			Status: state.NetworkStatusFoundationReady,
			AWS: &types.NetworkStateAWS{
				Foundation: types.NetworkStateAWSFoundation{
					Readiness: types.NetworkStateAWSFoundationReadiness{
						PublicRouting: state.PublicRoutingReady,
					},
					VPC: types.NetworkStateAWSVPC{ID: "vpc-test", Status: state.ResourceNodeStatusReady},
				},
			},
		},
	}
}
