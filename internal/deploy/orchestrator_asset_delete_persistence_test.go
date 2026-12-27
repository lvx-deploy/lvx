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
	"errors"
	"io"
	"lvx-deploy/internal/deploy/deployment"
	"lvx-deploy/internal/deploy/render"
	"strings"
	"testing"

	"lvx-deploy/internal/repository"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

type retryingAssetDeleteProvider struct {
	stubCloudProvider
	modelCalls    int
	imageCalls    int
	modelAttempts []int
	imageAttempts []int
}

func (p *retryingAssetDeleteProvider) DeleteModel(_ context.Context, model state.Model, _ string, observer ModelDeleteStepObserver) error {
	p.modelCalls++
	p.modelAttempts = append(p.modelAttempts, assetJournalAttempt(modelJournalForTest(model)))
	if err := observer(deployment.StepEvent{StepKey: types.StepAWSModelDeleteStart, Status: state.StatusRunning}); err != nil {
		return err
	}
	if p.modelCalls == 1 {
		if err := observer(deployment.StepEvent{StepKey: types.StepAWSModelS3Delete, Status: state.StatusRunning}); err != nil {
			return err
		}
		if err := observer(deployment.StepEvent{StepKey: types.StepAWSModelS3Delete, Status: state.StatusFailed, Error: "partial S3 delete"}); err != nil {
			return err
		}
		return errors.New("partial S3 delete")
	}
	if err := observer(deployment.StepEvent{StepKey: types.StepAWSModelS3Delete, Status: state.StatusSkipped, Message: "already absent"}); err != nil {
		return err
	}
	return observer(deployment.StepEvent{StepKey: types.StepAWSModelDeleteComplete, Status: state.StatusSuccess})
}

func (p *retryingAssetDeleteProvider) DeleteImage(_ context.Context, image state.Image, _, _ string, observer ImageDeleteStepObserver) error {
	p.imageCalls++
	p.imageAttempts = append(p.imageAttempts, assetJournalAttempt(imageJournalForTest(image)))
	if err := observer(deployment.StepEvent{StepKey: types.StepAWSImageDeleteStart, Status: state.StatusRunning}); err != nil {
		return err
	}
	if p.imageCalls == 1 {
		if err := observer(deployment.StepEvent{StepKey: types.StepAWSImageDeregisterAMI, Status: state.StatusRunning}); err != nil {
			return err
		}
		if err := observer(deployment.StepEvent{StepKey: types.StepAWSImageDeregisterAMI, Status: state.StatusSuccess}); err != nil {
			return err
		}
		if err := observer(deployment.StepEvent{StepKey: types.StepAWSImageS3Purge, Status: state.StatusRunning}); err != nil {
			return err
		}
		if err := observer(deployment.StepEvent{StepKey: types.StepAWSImageS3Purge, Status: state.StatusFailed, Error: "S3 purge failed"}); err != nil {
			return err
		}
		return errors.New("S3 purge failed")
	}
	if err := observer(deployment.StepEvent{StepKey: types.StepAWSImageDeregisterAMI, Status: state.StatusSkipped, Message: "already absent"}); err != nil {
		return err
	}
	if err := observer(deployment.StepEvent{StepKey: types.StepAWSImageS3Purge, Status: state.StatusSuccess}); err != nil {
		return err
	}
	return observer(deployment.StepEvent{StepKey: types.StepAWSImageDeleteComplete, Status: state.StatusSuccess})
}

func assetJournalAttempt(journal *state.AWSDeployJournal) int {
	if journal == nil {
		return 0
	}
	return journal.Attempt
}

func modelJournalForTest(model state.Model) *state.AWSDeployJournal {
	if model.AWS == nil {
		return nil
	}
	return model.AWS.DeployJournal
}

func imageJournalForTest(image state.Image) *state.AWSDeployJournal {
	if image.AWS == nil {
		return nil
	}
	return image.AWS.DeployJournal
}

func TestDeleteModel_PersistsFailureReloadsAndConverges(t *testing.T) {
	t.Chdir(t.TempDir())
	repo := repository.New()
	modelID := "mdl-test0001"
	writeAssetDeleteProjects(t, repo,
		plan.Project{
			ID: "prj-test0001",
			Models: []plan.Model{{
				Component: plan.Component{ID: modelID, Name: "weights", OnDeploy: common.ActionDelete},
			}},
		},
		state.Project{
			ID:       "prj-test0001",
			Provider: assetDeleteStateProvider(),
			Models: []state.Model{{
				Component: state.ComponentIDName(modelID, "weights"),
				Status:    state.ModelStatusReady,
			}},
		},
	)

	provider := &retryingAssetDeleteProvider{}
	o := readAssetDeleteOrchestrator(t, repo, provider)
	if err := o.deleteModels(context.Background()); err == nil || !containsError(err, "partial S3 delete") {
		t.Fatalf("first delete error = %v", err)
	}

	persisted, err := repo.ReadState()
	if err != nil {
		t.Fatal(err)
	}
	if len(persisted.Models) != 1 || persisted.Models[0].Status != state.ModelStatusError {
		t.Fatalf("persisted models = %+v", persisted.Models)
	}
	journal := persisted.Models[0].AWS.DeployJournal
	if journal == nil || journal.Operation != state.OperationDelete || journal.Status != state.StatusFailed || journal.Attempt != 1 {
		t.Fatalf("persisted model journal = %+v", journal)
	}
	if step := journal.Steps[types.StepAWSModelS3Delete]; step.Status != state.StatusFailed {
		t.Fatalf("persisted model S3 step = %+v", step)
	}
	failedPlan, err := repo.ReadPlan()
	if err != nil {
		t.Fatal(err)
	}
	if len(failedPlan.Models) != 1 || failedPlan.Models[0].ID != modelID || failedPlan.Models[0].OnDeploy != common.ActionDelete {
		t.Fatalf("failed model deletion changed plan intent: %+v", failedPlan.Models)
	}

	o = readAssetDeleteOrchestrator(t, repo, provider)
	if err := o.deleteModels(context.Background()); err != nil {
		t.Fatalf("retry delete: %v", err)
	}
	assertAssetRemovedFromFiles(t, repo, modelID, "")
	if len(provider.modelAttempts) != 2 || provider.modelAttempts[0] != 1 || provider.modelAttempts[1] != 2 {
		t.Fatalf("model attempts = %v, want [1 2]", provider.modelAttempts)
	}
}

func TestDeleteImage_PersistsAMIProgressReloadsAndConverges(t *testing.T) {
	t.Chdir(t.TempDir())
	repo := repository.New()
	imageID := "img-test0001"
	writeAssetDeleteProjects(t, repo,
		plan.Project{
			ID:       "prj-test0001",
			Provider: plan.Provider{AWS: &plan.ProviderAWS{Region: "us-west-2"}},
			Images: []plan.Image{{
				Component: plan.Component{ID: imageID, Name: "bundle", OnDeploy: common.ActionDelete},
			}},
		},
		state.Project{
			ID:       "prj-test0001",
			Provider: assetDeleteStateProvider(),
			Images: []state.Image{{
				Component: state.ComponentIDName(imageID, "bundle"),
				Status:    state.ImageStatusReady,
				Build: state.ImageBuild{Destination: state.ImageDestination{
					AMIID:           "ami-test0001",
					RootSnapshotIDs: []string{"snap-test0001"},
				}},
			}},
		},
	)

	provider := &retryingAssetDeleteProvider{}
	o := readAssetDeleteOrchestrator(t, repo, provider)
	if err := o.deleteImages(context.Background(), nil); err == nil || !containsError(err, "S3 purge failed") {
		t.Fatalf("first delete error = %v", err)
	}

	persisted, err := repo.ReadState()
	if err != nil {
		t.Fatal(err)
	}
	if len(persisted.Images) != 1 || persisted.Images[0].Status != state.ImageStatusError {
		t.Fatalf("persisted images = %+v", persisted.Images)
	}
	journal := persisted.Images[0].AWS.DeployJournal
	if journal == nil || journal.Operation != state.OperationDelete || journal.Status != state.StatusFailed || journal.Attempt != 1 {
		t.Fatalf("persisted image journal = %+v", journal)
	}
	if step := journal.Steps[types.StepAWSImageDeregisterAMI]; step.Status != state.StatusSuccess {
		t.Fatalf("persisted AMI step = %+v", step)
	}
	if step := journal.Steps[types.StepAWSImageS3Purge]; step.Status != state.StatusFailed {
		t.Fatalf("persisted S3 step = %+v", step)
	}
	if persisted.Images[0].Build.Destination.AMIID != "ami-test0001" ||
		len(persisted.Images[0].Build.Destination.RootSnapshotIDs) != 1 {
		t.Fatalf("failed image deletion lost retry resource IDs: %+v", persisted.Images[0].Build.Destination)
	}
	failedPlan, err := repo.ReadPlan()
	if err != nil {
		t.Fatal(err)
	}
	if len(failedPlan.Images) != 1 || failedPlan.Images[0].ID != imageID || failedPlan.Images[0].OnDeploy != common.ActionDelete {
		t.Fatalf("failed image deletion changed plan intent: %+v", failedPlan.Images)
	}

	o = readAssetDeleteOrchestrator(t, repo, provider)
	if err := o.deleteImages(context.Background(), nil); err != nil {
		t.Fatalf("retry delete: %v", err)
	}
	assertAssetRemovedFromFiles(t, repo, "", imageID)
	if len(provider.imageAttempts) != 2 || provider.imageAttempts[0] != 1 || provider.imageAttempts[1] != 2 {
		t.Fatalf("image attempts = %v, want [1 2]", provider.imageAttempts)
	}
}

func writeAssetDeleteProjects(t *testing.T, repo *repository.ProjectRepository, planProject plan.Project, stateProject state.Project) {
	t.Helper()
	planProject.Network = plan.DefaultNetwork("", 0)
	if err := repo.WritePlan(planProject); err != nil {
		t.Fatal(err)
	}
	if err := repo.WriteState(stateProject); err != nil {
		t.Fatal(err)
	}
}

func assetDeleteStateProvider() state.ProjectProvider {
	return state.ProjectProvider{AWS: &state.ProviderAWS{
		Region:  "us-west-2",
		Storage: state.Storage{BucketName: "bucket"},
	}}
}

func readAssetDeleteOrchestrator(t *testing.T, repo *repository.ProjectRepository, provider CloudProvider) *Orchestrator {
	t.Helper()
	stateProject, planProject, err := repo.ReadBothProjects()
	if err != nil {
		t.Fatal(err)
	}
	o, err := NewOrchestrator(&planProject, &stateProject)
	if err != nil {
		t.Fatal(err)
	}
	o.RegisterProvider(common.ProviderAWS, provider)
	o.renderer = render.NewRendererWithWriter(io.Discard)
	return o
}

func assertAssetRemovedFromFiles(t *testing.T, repo *repository.ProjectRepository, modelID, imageID string) {
	t.Helper()
	planProject, err := repo.ReadPlan()
	if err != nil {
		t.Fatal(err)
	}
	stateProject, err := repo.ReadState()
	if err != nil {
		t.Fatal(err)
	}
	if modelID != "" && (len(planProject.Models) != 0 || len(stateProject.Models) != 0) {
		t.Fatalf("model %s remained: plan=%+v state=%+v", modelID, planProject.Models, stateProject.Models)
	}
	if imageID != "" && (len(planProject.Images) != 0 || len(stateProject.Images) != 0) {
		t.Fatalf("image %s remained: plan=%+v state=%+v", imageID, planProject.Images, stateProject.Images)
	}
}

func containsError(err error, want string) bool {
	return err != nil && strings.Contains(err.Error(), want)
}
