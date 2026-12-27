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

package deploy

import (
	"context"
	"testing"
	"time"

	"lvx-deploy/internal/repository"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

func TestProjectStorageTransitionDoesNotAliasPriorProvider(t *testing.T) {
	previous := state.ProjectProvider{AWS: &state.ProviderAWS{
		Region: "us-east-1", OperatorRoleARNs: []string{"role-original"},
	}}
	previous.AWS.TempEC2Workers.ModelStaging.Tasks = []common.StagingTask{{ID: "task-original"}}
	next := projectStorageTransition(previous, "bucket", "account", "us-west-2", time.Now())
	next.AWS.OperatorRoleARNs[0] = "role-changed"
	next.AWS.TempEC2Workers.ModelStaging.Tasks[0].ID = "task-changed"
	if previous.AWS.Region != "us-east-1" || previous.AWS.Storage.BucketName != "" ||
		previous.AWS.OperatorRoleARNs[0] != "role-original" || previous.AWS.TempEC2Workers.ModelStaging.Tasks[0].ID != "task-original" {
		t.Fatalf("transition mutated the previous provider: %+v", previous.AWS)
	}
}

func TestObservedProviderUpdateRefreshesRuntimeAndPreservesPriorSnapshot(t *testing.T) {
	desired := plan.Project{ID: "prj-test1234"}
	observed := state.Project{ID: desired.ID, Provider: state.ProjectProvider{AWS: &state.ProviderAWS{
		Region: "us-east-1", OperatorRoleARNs: []string{"original"},
	}}}
	o, err := NewOrchestrator(&desired, &observed)
	if err != nil {
		t.Fatal(err)
	}
	previous := o.StateProject.Provider.AWS
	o.updateObservedAWS(func(aws *state.ProviderAWS) {
		aws.OperatorRoleARNs[0] = "updated"
		aws.Secrets.DockerHub.CredentialsSecretARN = "arn:secret"
	})
	if previous.OperatorRoleARNs[0] != "original" || previous.Secrets.DockerHub.CredentialsSecretARN != "" {
		t.Fatal("provider update mutated the previous snapshot")
	}
	if o.Project.StateProvider.AWS == o.StateProject.Provider.AWS || o.Project.StateProvider.AWS.Secrets.DockerHub.CredentialsSecretARN != "arn:secret" {
		t.Fatal("provider update did not refresh the runtime view")
	}
}

type projectStorageProvider struct{}

func (projectStorageProvider) Name() string { return "storage" }
func (projectStorageProvider) EnsureProjectStagingBucket(context.Context) (string, string, error) {
	return "staging-bucket", "123456789012", nil
}

type completedStagingProvider struct{}

func (completedStagingProvider) Name() string { return "staging" }
func (completedStagingProvider) ReconcileProjectStaging(_ context.Context, observed *state.Project) error {
	observed.Models = []state.Model{{Component: state.ComponentIDName("mdl-1", "model"), Status: state.ModelStatusReady}}
	observed.Images = []state.Image{{Component: state.ComponentIDName("img-1", "image"), Status: state.ImageStatusReady}}
	return nil
}

func TestProjectStorageTransitionRetainsStateAndPersists(t *testing.T) {
	t.Chdir(t.TempDir())
	repo := repository.New()
	desired := plan.Project{ID: "prj-test1234"}
	observed := state.Project{
		ID: "prj-test1234",
		Provider: state.ProjectProvider{AWS: &state.ProviderAWS{
			Region: "us-east-1", BootstrapStackName: "existing-stack",
		}},
		Services: []state.Service{{Component: state.ComponentIDName("srv-only", "retained")}},
	}
	o, err := NewOrchestrator(&desired, &observed, WithRepository(repo))
	if err != nil {
		t.Fatal(err)
	}
	o.RegisterProvider(common.ProviderAWS, projectStorageProvider{})
	if err := o.deployProjectStorage(context.Background()); err != nil {
		t.Fatal(err)
	}
	if observed.Provider.AWS.Storage.BucketName != "" || observed.Provider.AWS.AccountID != "" {
		t.Fatalf("transition mutated input provider: %+v", observed.Provider.AWS)
	}
	got := o.StateProject.Provider.AWS
	if got.Storage.BucketName != "staging-bucket" || got.AccountID != "123456789012" || got.Region != "us-east-1" || got.BootstrapStackName != "existing-stack" {
		t.Fatalf("provider state after transition: %+v", got)
	}
	if o.Project.StateProvider.AWS == got || o.Project.StateProvider.AWS.Storage.BucketName != got.Storage.BucketName {
		t.Fatal("runtime view was not refreshed as an isolated snapshot")
	}
	if err := o.saveProjects(); err != nil {
		t.Fatal(err)
	}
	reloaded, err := repo.ReadState()
	if err != nil {
		t.Fatal(err)
	}
	if reloaded.Provider.AWS.Storage.BucketName != "staging-bucket" || len(reloaded.Services) != 1 || reloaded.Services[0].ID != "srv-only" {
		t.Fatalf("reloaded state lost storage or state-only service: %+v", reloaded)
	}
}

func TestWriteObservedStateUsesCurrentAssetState(t *testing.T) {
	t.Chdir(t.TempDir())
	repo := repository.New()
	desired := plan.Project{ID: "prj-test1234"}
	observed := state.Project{
		ID:     "prj-test1234",
		Models: []state.Model{{Component: state.ComponentIDName("mdl-1", "model"), Status: state.ModelStatusStaging}},
		Images: []state.Image{{Component: state.ComponentIDName("img-1", "image"), Status: state.ImageStatusBuilding}},
	}
	o, err := NewOrchestrator(&desired, &observed, WithRepository(repo))
	if err != nil {
		t.Fatal(err)
	}
	// Reconciliation replaces the slices, so the originally supplied state
	// must not be used as the source for a later network audit checkpoint.
	o.RegisterProvider(common.ProviderAWS, completedStagingProvider{})
	if err := o.reconcileStaging(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := o.WriteObservedState(); err != nil {
		t.Fatal(err)
	}
	reloaded, err := repo.ReadState()
	if err != nil {
		t.Fatal(err)
	}
	if len(reloaded.Models) != 1 || reloaded.Models[0].Status != state.ModelStatusReady || len(reloaded.Images) != 1 || reloaded.Images[0].Status != state.ImageStatusReady {
		t.Fatalf("checkpoint did not use reconciled assets: models=%+v images=%+v", reloaded.Models, reloaded.Images)
	}
}

func TestOrchestratorOwnsAssetSlices(t *testing.T) {
	desired := plan.Project{ID: "prj-test1234"}
	observed := state.Project{
		ID:     "prj-test1234",
		Models: []state.Model{{Component: state.ComponentID("mdl-only"), Status: state.ModelStatusStaging}},
		Images: []state.Image{{Component: state.ComponentID("img-only"), Status: state.ImageStatusBuilding}},
	}
	o, err := NewOrchestrator(&desired, &observed)
	if err != nil {
		t.Fatal(err)
	}
	o.StateProject.Models[0].Status = state.ModelStatusReady
	o.StateProject.Images[0].Status = state.ImageStatusReady
	if observed.Models[0].Status != state.ModelStatusStaging || observed.Images[0].Status != state.ImageStatusBuilding {
		t.Fatal("mutating orchestrator assets changed the input slices")
	}
	observed.Models[0].Status = state.ModelStatusError
	observed.Images[0].Status = state.ImageStatusError
	if o.StateProject.Models[0].Status != state.ModelStatusReady || o.StateProject.Images[0].Status != state.ImageStatusReady {
		t.Fatal("mutating input slices changed orchestrator assets")
	}
}
