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

package planner

import (
	"context"
	"testing"

	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

func TestCompareProject_DeletePending(t *testing.T) {
	diff := compareProject(&types.Project{OnDeploy: common.ActionDelete}, &types.Project{})
	if !diff.DeletePending {
		t.Fatal("expected DeletePending when project on_deploy is DELETE")
	}
	diff = compareProject(&types.Project{}, &types.Project{})
	if diff.DeletePending {
		t.Fatal("expected no DeletePending without on_deploy DELETE")
	}
}

func TestCompareProject_ToDestroyShellWhenNoLiveComponents(t *testing.T) {
	planProj := &types.Project{
		ID:       "prj-test1234",
		OnDeploy: common.ActionDelete,
	}
	stateProj := &types.Project{
		ID: "prj-test1234",
		StateProvider: state.ProjectProvider{
			AWS: &state.ProviderAWS{
				Storage: state.Storage{BucketName: "lvx-prj-test1234"},
			},
		},
	}
	diff := compareProject(planProj, stateProj)
	if !diff.DeletePending || !diff.ToDestroyShell {
		t.Fatalf("expected shell delete pending, got %+v", diff)
	}
	if diff.Count() != 1 {
		t.Fatalf("expected Count 1, got %d", diff.Count())
	}
}

func TestCompareProject_ShellDeleteBlockedByLiveComponents(t *testing.T) {
	planProj := &types.Project{
		ID:       "prj-test1234",
		OnDeploy: common.ActionDelete,
		Assets: types.ProjectAssets{
			Models: []plan.Model{{
				Component: plan.Component{ID: "mdl-test1234", Name: "alpha"},
			}},
			StateModels: []state.Model{{
				Component: state.ComponentID("mdl-test1234"),
				Status:    state.ModelStatusReady,
			}},
		},
	}
	stateProj := &types.Project{
		ID: "prj-test1234",
		StateProvider: state.ProjectProvider{
			AWS: &state.ProviderAWS{
				Storage: state.Storage{BucketName: "lvx-prj-test1234"},
			},
		},
		Assets: types.ProjectAssets{
			StateModels: []state.Model{{
				Component: state.ComponentID("mdl-test1234"),
				Status:    state.ModelStatusReady,
			}},
		},
	}
	diff := compareProject(planProj, stateProj)
	if !diff.DeletePending || diff.ToDestroyShell {
		t.Fatalf("expected delete pending without shell destroy, got %+v", diff)
	}
}

func TestBuildExecutionPlan_ProjectShellDeleteOp(t *testing.T) {
	planProj := &types.Project{
		ID:       "prj-test1234",
		OnDeploy: common.ActionDelete,
	}
	stateProj := &types.Project{
		ID: "prj-test1234",
		StateProvider: state.ProjectProvider{
			AWS: &state.ProviderAWS{
				Storage: state.Storage{BucketName: "lvx-prj-test1234"},
			},
		},
	}

	execPlan, err := BuildExecutionPlan(planProj, stateProj, ExecutionPlanOptions{Mode: PlanModeLocal})
	if err != nil {
		t.Fatal(err)
	}
	if !execPlan.HasProjectShellDelete() {
		t.Fatal("expected project shell delete in execution plan")
	}
	if len(execPlan.Operations) != 1 {
		t.Fatalf("expected 1 operation, got %d", len(execPlan.Operations))
	}
	op := execPlan.Operations[0]
	if op.Action != common.ActionDelete || op.ComponentType != common.ComponentKindProject {
		t.Fatalf("expected project DELETE, got %s %s", op.Action, op.ComponentType)
	}
}

func TestBuildExecutionPlan_ProjectCascadeIncludesShellDeleteAfterNetwork(t *testing.T) {
	planNetwork := testPlanNetwork(true)
	planNetwork.Plan.Foundation.OnDeploy = common.ActionDelete
	planNetwork.Plan.Edge.OnDeploy = common.ActionDelete

	planProj := &types.Project{
		ID:       "prj-test1234",
		OnDeploy: common.ActionDelete,
		Network:  planNetwork,
	}
	stateProj := &types.Project{
		ID:      "prj-test1234",
		Network: testStateNetwork(state.NetworkStatusReady),
		StateProvider: state.ProjectProvider{
			AWS: &state.ProviderAWS{
				Storage: state.Storage{BucketName: "lvx-prj-test1234"},
			},
		},
	}

	execPlan, err := BuildExecutionPlan(planProj, stateProj, ExecutionPlanOptions{Mode: PlanModeLocal})
	if err != nil {
		t.Fatal(err)
	}
	if !execPlan.HasNetworkDestroy() {
		t.Fatal("expected cascade execution plan to include network deletion")
	}

	// A cascade must put the shell delete in the executable plan after its
	// prerequisites. The original defect replaced the plan network with the
	// state network instead of overlaying only state, which erased both network
	// DELETE intents. The formatter could still show a deferred shell operation,
	// but DeployPlan saw this frozen predicate as false and reported success after
	// network deletion without deleting the project shell.
	if !execPlan.HasProjectShellDelete() {
		t.Fatal("expected cascade execution plan to include project shell deletion after network deletion")
	}
	if len(execPlan.Operations) != 2 {
		t.Fatalf("expected network + project shell delete operations, got %d", len(execPlan.Operations))
	}
	networkOp := execPlan.Operations[0]
	if networkOp.Action != common.ActionDelete || networkOp.ComponentType != common.ComponentKindNetwork {
		t.Fatalf("expected network DELETE first, got %s %s", networkOp.Action, networkOp.ComponentType)
	}
	shellOp := execPlan.Operations[1]
	if shellOp.Action != common.ActionDelete || shellOp.ComponentType != common.ComponentKindProject {
		t.Fatalf("expected project DELETE last, got %s %s", shellOp.Action, shellOp.ComponentType)
	}
	if shellOp.Number != shellOp.Total {
		t.Fatalf("expected project shell to be final operation, got %d/%d", shellOp.Number, shellOp.Total)
	}
}

func TestProjectDeletePending_RecordsSuppressedForwardWork(t *testing.T) {
	planProj := &types.Project{
		ID:       "prj-test1234",
		OnDeploy: common.ActionDelete,
		Assets: types.ProjectAssets{
			Models: []plan.Model{{
				Component: plan.Component{
					ID:       "mdl-test1234",
					Name:     "alpha",
					OnDeploy: common.ActionCreate,
				},
				Ref: "org/model-a",
			}},
		},
	}
	stateProj := &types.Project{ID: "prj-test1234"}

	diff := comparePlanToState(planProj, stateProj)
	if !diff.Project.SuppressedForwardWork {
		t.Fatal("expected SuppressedForwardWork when plan adds model during project delete")
	}
	if len(diff.Models.ToStage) != 0 {
		t.Fatalf("expected staging suppressed, got %d models to stage", len(diff.Models.ToStage))
	}
}

func TestProjectDeletePending_SuppressesCreateAndStagingOps(t *testing.T) {
	planProj := &types.Project{
		ID:       "prj-test1234",
		OnDeploy: common.ActionDelete,
		Provider: plan.Provider{AWS: &plan.ProviderAWS{Region: "us-west-1"}},
		Credentials: plan.Credentials{
			DockerHub: plan.DockerHubCredentials{
				OnDeploy: common.ActionCreate,
				Username: "alice",
			},
			HuggingFace: plan.HuggingFaceCredentials{Enabled: true,
				OnDeploy: common.ActionCreate,
			},
		},
		Assets: types.ProjectAssets{
			Models: []plan.Model{{
				Component: plan.Component{
					ID:       "mdl-test1234",
					Name:     "alpha",
					OnDeploy: common.ActionCreate,
				},
				Ref: "org/model-a",
			}},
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
		Network: &types.Network{
			Plan: types.NetworkConfig{
				Foundation: types.NetworkFoundationConfig{
					Enabled:   true,
					OnDeploy:  common.ActionCreate,
					CIDR:      "10.77.0.0/16",
					ZoneCount: 2,
				},
				Edge: types.NetworkEdgeConfig{
					Enabled:  true,
					OnDeploy: common.ActionCreate,
				},
			},
		},
		Services: []types.Service{{
			ID:       "srv-test1234",
			OnDeploy: common.ActionCreate,
			Plan:     types.ServiceConfig{Name: "api", ImageID: "img-test1234"},
		}},
		Endpoints: []types.Endpoint{{
			ID:       "ept-test1234",
			OnDeploy: common.ActionCreate,
			Plan:     types.EndpointConfig{Name: "public", ServiceID: "srv-test1234"},
		}},
		Keys: []types.Key{{
			ID:       "key-test1234",
			OnDeploy: common.ActionCreate,
			Plan:     types.KeyConfig{Name: "default", EndpointID: "ept-test1234"},
		}},
	}
	stateProj := &types.Project{ID: "prj-test1234"}

	execPlan, err := BuildExecutionPlan(planProj, stateProj, ExecutionPlanOptions{Mode: PlanModeLocal})
	if err != nil {
		t.Fatal(err)
	}
	if !execPlan.HasProjectDeletePending() {
		t.Fatal("expected project delete pending")
	}
	if execPlan.NeedsProjectStorage() {
		t.Fatal("expected no project storage create while project delete is pending")
	}
	if execPlan.NeedsCredentialsDeploy() {
		t.Fatal("expected no credential create while project delete is pending")
	}
	if execPlan.NeedsModelStaging() || execPlan.NeedsImageBuild() {
		t.Fatal("expected no staging/build work while project delete is pending")
	}
	if execPlan.HasNetworkFoundationWork() || execPlan.HasNetworkEdgeCreate() {
		t.Fatal("expected no network create while project delete is pending")
	}
	if len(execPlan.Operations) != 1 {
		t.Fatalf("expected only project shell delete with no deployed components, got %d", len(execPlan.Operations))
	}
	if execPlan.Operations[0].ComponentType != common.ComponentKindProject {
		t.Fatalf("expected project shell delete op, got %s", execPlan.Operations[0].ComponentType)
	}
}

func TestProjectDeletePending_PreservesComponentDeleteOps(t *testing.T) {
	planProj := &types.Project{
		ID:       "prj-test1234",
		OnDeploy: common.ActionDelete,
		Assets: types.ProjectAssets{
			Models: []plan.Model{{
				Component: plan.Component{
					ID:       "mdl-test1234",
					Name:     "alpha",
					OnDeploy: common.ActionDelete,
				},
			}},
		},
	}
	stateProj := &types.Project{
		ID: "prj-test1234",
		Assets: types.ProjectAssets{
			StateModels: []state.Model{{
				Component: state.ComponentID("mdl-test1234"),
				Status:    state.ModelStatusReady,
			}},
		},
	}

	execPlan, err := BuildExecutionPlan(planProj, stateProj, ExecutionPlanOptions{Mode: PlanModeLocal})
	if err != nil {
		t.Fatal(err)
	}
	if len(execPlan.Operations) != 2 {
		t.Fatalf("expected model delete + project shell delete, got %d", len(execPlan.Operations))
	}
	op := execPlan.Operations[0]
	if op.Action != common.ActionDelete || op.ComponentType != common.ComponentKindModel {
		t.Fatalf("expected model DELETE first, got %s %s", op.Action, op.ComponentType)
	}
	shellOp := execPlan.Operations[1]
	if shellOp.ComponentType != common.ComponentKindProject {
		t.Fatalf("expected project shell delete second, got %s", shellOp.ComponentType)
	}
}

func TestProjectDeletePending_PreservesCredentialDeleteOps(t *testing.T) {
	planProj := &types.Project{
		ID:       "prj-test1234",
		OnDeploy: common.ActionDelete,
		Provider: plan.Provider{AWS: &plan.ProviderAWS{Region: "us-west-1"}},
		Credentials: plan.Credentials{
			DockerHub: plan.DockerHubCredentials{
				OnDeploy: common.ActionDelete,
				Username: "alice",
			},
		},
	}
	stateProj := &types.Project{
		ID: "prj-test1234",
		StateProvider: state.ProjectProvider{
			AWS: &state.ProviderAWS{
				Storage: state.Storage{BucketName: "lvx-bucket"},
				Secrets: state.ProviderSecrets{
					DockerHub: state.DockerHubSecret{
						CredentialsSecretARN: "arn:aws:secretsmanager:us-west-1:123:secret:docker-hub",
					},
				},
			},
		},
	}

	execPlan, err := BuildExecutionPlan(planProj, stateProj, ExecutionPlanOptions{Mode: PlanModeLocal})
	if err != nil {
		t.Fatal(err)
	}
	if !execPlan.NeedsCredentialsDeploy() {
		t.Fatal("expected credential delete to remain planned")
	}
	found := false
	for _, op := range execPlan.Operations {
		if op.ComponentID == DockerHubCredentialsComponentID && op.Action == common.ActionDelete {
			found = true
			break
		}
	}
	if !found {
		t.Fatal("expected Docker Hub credential delete operation")
	}
}

func TestBuildExecutionPlan_DeployAuditSkippedWhenProjectDeletePending(t *testing.T) {
	planNet := testPlanNetwork(true)
	planNet.Plan.Foundation.OnDeploy = common.ActionCreate

	project := &types.Project{
		ID:       "prj-test",
		OnDeploy: common.ActionDelete,
		Network:  planNet,
	}
	stateProject := &types.Project{
		ID:      "prj-test",
		Network: testStateNetwork(state.NetworkStatusFoundationReady),
	}

	execPlan, err := BuildExecutionPlan(project, stateProject, ExecutionPlanOptions{
		Mode: PlanModeDeploy,
		NetworkFoundationAudit: func(_ context.Context) (*NetworkFoundationAuditResult, error) {
			t.Fatal("network foundation audit should not run while project delete is pending")
			return nil, nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if execPlan.HasNetworkFoundationWork() {
		t.Fatal("expected no network foundation work while project delete is pending")
	}
}
