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

package statejournal

import (
	"testing"
	"time"

	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/state"
)

func TestNormalizeProject_CompactsUncompactedServiceJournal(t *testing.T) {
	sp := &state.Project{
		Services: []state.Service{{
			Status: state.ServiceStatusActive,
			AWS: &state.ServiceAWS{
				DeployJournal: &state.AWSDeployJournal{
					Status: state.StatusSuccess,
					Steps: map[string]state.Step{
						types.StepAWSServiceDeployComplete: {Status: state.StatusSuccess},
					},
					Resources: map[string]state.AWSDeployResource{
						types.ResourceKeyServiceASG: {Name: "asg-1"},
					},
				},
			},
		}},
	}

	NormalizeProject(sp)

	j := sp.Services[0].AWS.DeployJournal
	if !IsCompact(j) {
		t.Fatalf("expected compact journal, got %+v", j)
	}
	if j.Resources[types.ResourceKeyServiceASG].Name != "asg-1" {
		t.Fatalf("resources = %+v", j.Resources)
	}
}

func TestNormalizeProject_RetainsDeployingJournal(t *testing.T) {
	sp := &state.Project{
		Services: []state.Service{{
			Status: state.ServiceStatusDeploying,
			AWS: &state.ServiceAWS{
				DeployJournal: &state.AWSDeployJournal{
					Status: state.StatusRunning,
					Steps: map[string]state.Step{
						types.StepAWSServiceWaitReady: {Status: state.StatusRunning},
					},
				},
			},
		}},
	}

	NormalizeProject(sp)

	if len(sp.Services[0].AWS.DeployJournal.Steps) != 1 {
		t.Fatal("expected deploying journal unchanged")
	}
}

func TestNormalizeProject_TrimsReadyModelStaging(t *testing.T) {
	now := time.Now().UTC()
	sp := &state.Project{
		Models: []state.Model{{
			Status: state.ModelStatusReady,
			Staging: state.ModelStaging{
				Status:   common.StagingTaskStatusSucceeded,
				Phase:    common.StagingPhaseCompleted,
				TaskID:   "tsk-old",
				QueueURI: "s3://bucket/queue",
				Progress: common.StagingProgress{
					Phase:   common.StagingPhaseDownloading,
					Percent: 42,
					Message: "uncompacted",
				},
				CompletedAt: &now,
				Destination: common.StagingDestinationS3{
					URI:         "s3://bucket/models/mdl-1/",
					ProgressKey: ".lvx-deploy/tasks/model/mdl-1/progress.json",
				},
			},
		}},
	}

	NormalizeProject(sp)

	st := sp.Models[0].Staging
	if st.Progress.Message != "" || st.TaskID != "" || st.QueueURI != "" {
		t.Fatalf("expected trimmed staging overlay, got %+v", st)
	}
	if st.Destination.ProgressKey != "" {
		t.Fatalf("progress_key = %q, want cleared on READY", st.Destination.ProgressKey)
	}
	if st.Destination.URI == "" || st.CompletedAt == nil {
		t.Fatalf("expected destination + completed_at preserved, got %+v", st)
	}
}

func TestNormalizeProject_TrimsReadyImageBuild(t *testing.T) {
	sp := &state.Project{
		Images: []state.Image{{
			Status: state.ImageStatusReady,
			Build: state.ImageBuild{
				Status: common.StagingTaskStatusSucceeded,
				Phase:  common.StagingPhaseCompleted,
				Progress: common.StagingProgress{
					Phase:   common.StagingPhaseWarming,
					Percent: 80,
				},
				Destination: state.ImageDestination{AMIID: "ami-123"},
			},
		}},
	}

	NormalizeProject(sp)

	b := sp.Images[0].Build
	if b.Progress.Percent != 0 || b.TaskID != "" {
		t.Fatalf("expected trimmed build overlay, got %+v", b)
	}
	if b.Destination.AMIID != "ami-123" {
		t.Fatalf("destination = %+v", b.Destination)
	}
}

func TestNormalizeProject_TrimsTerminalStagingQueue(t *testing.T) {
	sp := &state.Project{
		Provider: state.ProjectProvider{
			AWS: &state.ProviderAWS{
				TempEC2Workers: state.StagingWorkers{
					ModelStaging: common.StagingQueue{
						Tasks: []common.StagingTask{{
							ID:     "tsk-done",
							Status: common.StagingTaskStatusSucceeded,
						}},
					},
				},
			},
		},
	}

	NormalizeProject(sp)

	if len(sp.Provider.AWS.TempEC2Workers.ModelStaging.Tasks) != 0 {
		t.Fatalf("queue = %+v", sp.Provider.AWS.TempEC2Workers.ModelStaging)
	}
	if !sp.Provider.AWS.TempEC2Workers.Idle() {
		t.Fatalf("workers = %+v, want idle", sp.Provider.AWS.TempEC2Workers)
	}
}

func TestNormalizeProject_DropsIdleTempEC2WorkersShell(t *testing.T) {
	sp := &state.Project{
		Provider: state.ProjectProvider{
			AWS: &state.ProviderAWS{
				TempEC2Workers: state.StagingWorkers{
					ModelStaging: common.StagingQueue{Version: 0, Tasks: []common.StagingTask{}},
				},
			},
		},
	}

	NormalizeProject(sp)

	if !sp.Provider.AWS.TempEC2Workers.Idle() {
		t.Fatalf("temp_ec2_workers = %+v, want idle", sp.Provider.AWS.TempEC2Workers)
	}
}

func TestNormalizeProject_OmitsUnconfiguredCredentialSecrets(t *testing.T) {
	sp := &state.Project{
		Provider: state.ProjectProvider{
			AWS: &state.ProviderAWS{
				Secrets: state.ProviderSecrets{
					DockerHub: state.DockerHubSecret{
						CredentialsSecretARN: "arn:aws:secretsmanager:us-west-2:1:secret:docker",
					},
					HuggingFace: state.HuggingFaceSecret{CredentialsSecretARN: ""},
				},
			},
		},
	}

	NormalizeProject(sp)

	if !state.HuggingFaceSecretEmpty(sp.Provider.AWS.Secrets.HuggingFace) {
		t.Fatalf("hugging face = %+v, want empty", sp.Provider.AWS.Secrets.HuggingFace)
	}
	if sp.Provider.AWS.Secrets.DockerHub.CredentialsSecretARN == "" {
		t.Fatal("docker hub ARN should remain")
	}
}

func TestNormalizeProject_ClearsUnconfiguredWorkerInfra(t *testing.T) {
	sp := &state.Project{
		Provider: state.ProjectProvider{
			AWS: &state.ProviderAWS{
				ModelWorkerInfra: state.WorkerInfra{
					IAMRoleName:         "",
					InstanceProfileName: "",
					SGID:                "",
				},
				ImageBuildWorkerInfra: state.WorkerInfra{
					IAMRoleName: "lvx-prj-test-shared-build",
				},
			},
		},
	}

	NormalizeProject(sp)

	if sp.Provider.AWS.ModelWorkerInfra.Configured() {
		t.Fatalf("model worker infra = %+v, want unconfigured", sp.Provider.AWS.ModelWorkerInfra)
	}
	if !sp.Provider.AWS.ImageBuildWorkerInfra.Configured() {
		t.Fatalf("image build worker infra = %+v, want configured", sp.Provider.AWS.ImageBuildWorkerInfra)
	}
}

func TestNormalizeProject_ClearsEmptyComponentMeta(t *testing.T) {
	created := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	sp := &state.Project{
		Models: []state.Model{{
			Component: state.Component{ID: "mdl-1"},
		}},
		Services: []state.Service{{
			Component: state.Component{
				ID:   "srv-1",
				Meta: common.ComponentMeta{CreatedAt: created},
			},
		}},
		Provider: state.ProjectProvider{
			AWS: &state.ProviderAWS{
				Secrets: state.ProviderSecrets{
					HuggingFace: state.HuggingFaceSecret{},
				},
			},
		},
	}

	NormalizeProject(sp)

	if !state.ComponentMetaEmpty(sp.Models[0].Meta) {
		t.Fatalf("model meta = %+v, want empty", sp.Models[0].Meta)
	}
	if sp.Services[0].Meta.CreatedAt != created {
		t.Fatalf("service meta = %+v, want preserved created_at", sp.Services[0].Meta)
	}
	if !state.ComponentMetaEmpty(sp.Provider.AWS.Secrets.HuggingFace.Meta) {
		t.Fatalf("hf meta = %+v, want empty", sp.Provider.AWS.Secrets.HuggingFace.Meta)
	}
}
