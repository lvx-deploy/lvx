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
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
	"testing"

	"lvx-deploy/internal/types"
)

func TestCompareCredentials_DockerHubSecretCreateWhenBucketExists(t *testing.T) {
	plan := &types.Project{
		Provider: plan.Provider{AWS: &plan.ProviderAWS{Region: "us-west-1"}},
		Credentials: plan.Credentials{
			DockerHub: plan.DockerHubCredentials{
				OnDeploy: common.ActionCreate,
				Username: "alice",
			},
		},
	}
	state := &types.Project{
		StateProvider: state.ProjectProvider{
			AWS: &state.ProviderAWS{
				Storage: state.Storage{BucketName: "lvx-bucket"},
			},
		},
	}

	storageDiff := compareProjectStorage(plan, state)
	if storageDiff.NeedsBucket {
		t.Fatal("expected bucket to already exist")
	}
	credsDiff := compareCredentials(plan, state)
	if credsDiff.DockerHubSecret != common.ActionCreate {
		t.Fatalf("expected Docker Hub CREATE, got %q", credsDiff.DockerHubSecret)
	}

	ops := NewPlanner(plan, state).BuildOperations()
	if len(ops) != 1 {
		t.Fatalf("expected 1 operation, got %d", len(ops))
	}
	if ops[0].ComponentType != common.ComponentKindCredentials {
		t.Fatalf("expected credentials kind, got %q", ops[0].ComponentType)
	}
	if ops[0].ComponentID != DockerHubCredentialsComponentID {
		t.Fatalf("expected Docker Hub credentials op, got %q", ops[0].ComponentID)
	}
	if ops[0].Action != common.ActionCreate {
		t.Fatalf("expected CREATE action, got %q", ops[0].Action)
	}
}

func TestCompareCredentials_DockerHubCreateRetriesAfterSecretCheckpoint(t *testing.T) {
	desired := &types.Project{}
	desired.Credentials.DockerHub.Username = "docker-user"
	desired.Credentials.DockerHub.OnDeploy = common.ActionCreate
	observed := &types.Project{}
	observed.StateProvider.AWS = &state.ProviderAWS{}
	observed.StateProvider.AWS.Secrets.DockerHub.CredentialsSecretARN = "arn:aws:secretsmanager:us-east-1:123456789012:secret:cache"
	if got := compareDockerHubSecret(desired, observed); got != common.ActionUpdate {
		t.Fatalf("pending cache reconciliation planned action = %q", got)
	}
}

func TestCompareCredentials_DockerHubSecretDeleteWhenMarkedInPlan(t *testing.T) {
	plan := &types.Project{
		Provider: plan.Provider{AWS: &plan.ProviderAWS{Region: "us-west-1"}},
		Credentials: plan.Credentials{
			DockerHub: plan.DockerHubCredentials{
				OnDeploy: common.ActionDelete,
				Username: "alice",
			},
		},
	}
	state := &types.Project{
		StateProvider: state.ProjectProvider{
			AWS: &state.ProviderAWS{
				Storage: state.Storage{BucketName: "lvx-bucket"},
				Secrets: state.ProviderSecrets{
					DockerHub: state.DockerHubSecret{
						CredentialsSecretARN: "arn:aws:secretsmanager:us-west-1:123:secret:ecr-pullthroughcache/prj-x/docker-hub-abc",
					},
				},
			},
		},
	}

	credsDiff := compareCredentials(plan, state)
	if credsDiff.DockerHubSecret != common.ActionDelete {
		t.Fatalf("expected Docker Hub DELETE, got %q", credsDiff.DockerHubSecret)
	}
}

func TestCompareCredentials_DockerHubSecretDeleteWhenRemovedFromPlan(t *testing.T) {
	plan := &types.Project{
		Provider: plan.Provider{AWS: &plan.ProviderAWS{Region: "us-west-1"}},
	}
	state := &types.Project{
		StateProvider: state.ProjectProvider{
			AWS: &state.ProviderAWS{
				Storage: state.Storage{BucketName: "lvx-bucket"},
				Secrets: state.ProviderSecrets{
					DockerHub: state.DockerHubSecret{
						CredentialsSecretARN: "arn:aws:secretsmanager:us-west-1:123:secret:ecr-pullthroughcache/prj-x/docker-hub-abc",
					},
				},
			},
		},
	}

	credsDiff := compareCredentials(plan, state)
	if credsDiff.DockerHubSecret != "" {
		t.Fatalf("expected no Docker Hub delete without on_deploy DELETE, got %q", credsDiff.DockerHubSecret)
	}
}

func TestCompareCredentials_HuggingFaceSecretCreateWhenBucketExists(t *testing.T) {
	plan := &types.Project{
		Provider: plan.Provider{AWS: &plan.ProviderAWS{Region: "us-west-1"}},
		Credentials: plan.Credentials{
			HuggingFace: plan.HuggingFaceCredentials{Enabled: true,
				OnDeploy: common.ActionCreate,
			},
		},
	}
	state := &types.Project{
		StateProvider: state.ProjectProvider{
			AWS: &state.ProviderAWS{
				Storage: state.Storage{BucketName: "lvx-bucket"},
			},
		},
	}

	credsDiff := compareCredentials(plan, state)
	if credsDiff.HuggingFaceSecret != common.ActionCreate {
		t.Fatalf("expected Hugging Face CREATE, got %q", credsDiff.HuggingFaceSecret)
	}

	ops := NewPlanner(plan, state).BuildOperations()
	if len(ops) != 1 {
		t.Fatalf("expected 1 operation, got %d", len(ops))
	}
	if ops[0].ComponentType != common.ComponentKindCredentials {
		t.Fatalf("expected credentials kind, got %q", ops[0].ComponentType)
	}
	if ops[0].ComponentID != HuggingFaceCredentialsComponentID {
		t.Fatalf("expected Hugging Face credentials op, got %q", ops[0].ComponentID)
	}
}

func TestCompareServices_CreateWhenMissingFromState(t *testing.T) {
	plan := &types.Project{
		Services: []types.Service{{
			ID:       "srv-test01",
			OnDeploy: common.ActionCreate,
			Plan:     types.ServiceConfig{Name: "api"},
		}},
	}
	state := &types.Project{}

	diff := compareServices(plan.Services, state.Services)
	if len(diff.ToCreate) != 1 {
		t.Fatalf("expected 1 service to create, got %d", len(diff.ToCreate))
	}
	if diff.ToCreate[0].ID != "srv-test01" {
		t.Fatalf("expected srv-test01, got %q", diff.ToCreate[0].ID)
	}
}

func TestCompareServices_RetryWhenNotActive(t *testing.T) {
	plan := &types.Project{
		Services: []types.Service{{
			ID:   "srv-test01",
			Plan: types.ServiceConfig{Name: "api"},
		}},
	}
	state := &types.Project{
		Services: []types.Service{{
			ID:   "srv-test01",
			Plan: types.ServiceConfig{Name: "api"},
			State: types.ServiceState{
				Status: state.ServiceStatusError,
			},
		}},
	}

	diff := compareServices(plan.Services, state.Services)
	if len(diff.ToCreate) != 1 {
		t.Fatalf("expected 1 service to create, got %d", len(diff.ToCreate))
	}
}

func TestCompareServices_UpdateWhenOnDeployUpdate(t *testing.T) {
	planProj := &types.Project{
		Services: []types.Service{{
			ID:       "srv-test01",
			OnDeploy: common.ActionUpdate,
			Plan: types.ServiceConfig{
				Name:    "api",
				ImageID: "img-test01",
				Scaling: plan.ServiceScaling{MinInstances: 2, MaxInstances: 2},
			},
		}},
	}
	stateProj := &types.Project{
		Services: []types.Service{{
			ID: "srv-test01",
			Plan: types.ServiceConfig{
				Name:    "api",
				ImageID: "img-test01",
				Scaling: plan.ServiceScaling{MinInstances: 1, MaxInstances: 1},
			},
			State: types.ServiceState{Status: state.ServiceStatusActive},
		}},
	}

	diff := compareServices(planProj.Services, stateProj.Services)
	if len(diff.ToUpdate) != 1 {
		t.Fatalf("expected 1 service to update, got ToUpdate=%d ToCreate=%d", len(diff.ToUpdate), len(diff.ToCreate))
	}
	if diff.ToUpdate[0].ID != "srv-test01" {
		t.Fatalf("expected srv-test01, got %q", diff.ToUpdate[0].ID)
	}
}

func TestCompareServices_ExplicitUpdateWithUnchangedScaling(t *testing.T) {
	scaling := plan.ServiceScaling{MinInstances: 1, MaxInstances: 2, ConcurrencyTarget: 1.8}
	planned := []types.Service{{ID: "srv-test01", OnDeploy: common.ActionUpdate, Plan: types.ServiceConfig{Name: "api", Scaling: scaling}}}
	observed := []types.Service{{ID: "srv-test01", Plan: types.ServiceConfig{Name: "api", Scaling: scaling}, State: types.ServiceState{Status: state.ServiceStatusActive}}}
	diff := compareServices(planned, observed)
	if len(diff.ToUpdate) != 1 || diff.ToUpdate[0].ID != "srv-test01" {
		t.Fatalf("explicit reconciliation was not planned: %+v", diff)
	}
}

func TestCompareServices_NoUpdateOnImageRebuildAlone(t *testing.T) {
	// Image fingerprint drift schedules image rebuild, not service UPDATE.
	// Services are immutable releases; adopt a new launch image via a new service.
	planProj := &types.Project{
		Assets: types.ProjectAssets{
			Images: []plan.Image{{
				Component: plan.ComponentID("img-test01"),
				Resolved: &plan.ImageResolution{
					Fingerprint: "sha256:new",
				},
			}},
		},
		Services: []types.Service{{
			ID: "srv-test01",
			Plan: types.ServiceConfig{
				Name:    "api",
				ImageID: "img-test01",
			},
		}},
	}
	stateProj := &types.Project{
		Assets: types.ProjectAssets{
			StateImages: []state.Image{{
				Component: state.ComponentID("img-test01"),
				Status:    state.ImageStatusReady,
				Build: state.ImageBuild{
					Destination: state.ImageDestination{
						AMIID:       "ami-old",
						Fingerprint: "sha256:old",
					},
				},
			}},
		},
		Services: []types.Service{{
			ID: "srv-test01",
			Plan: types.ServiceConfig{
				Name:    "api",
				ImageID: "img-test01",
			},
			State: types.ServiceState{Status: state.ServiceStatusActive},
		}},
	}

	srvDiff := compareServices(planProj.Services, stateProj.Services)
	if len(srvDiff.ToUpdate) != 0 || len(srvDiff.ToCreate) != 0 {
		t.Fatalf("expected no service ops on image rebuild alone, got ToUpdate=%d ToCreate=%d",
			len(srvDiff.ToUpdate), len(srvDiff.ToCreate))
	}

	imgDiff := compareImages(planProj.Assets.Images, stateProj.Assets.StateImages, stateProj)
	if len(imgDiff.ToBuild) != 1 {
		t.Fatalf("expected image rebuild, got ToBuild=%d", len(imgDiff.ToBuild))
	}
}
