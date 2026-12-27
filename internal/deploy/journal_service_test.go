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
	"fmt"
	"lvx-deploy/internal/deploy/deployment"
	"lvx-deploy/internal/statejournal"
	"testing"

	"lvx-deploy/internal/repository"
	"lvx-deploy/internal/types"
	plantypes "lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

func TestMarkServiceRunningCreatePreservesJournalResources(t *testing.T) {
	project := testObserved(&types.Project{
		Services: []types.Service{
			{
				ID: "srv-test",
				State: types.ServiceState{
					DeployJournal: &state.AWSDeployJournal{
						Resources: map[string]state.AWSDeployResource{
							types.ResourceKeyServiceTG: {ARN: "arn:tg"},
						},
					},
				},
			},
		},
	})
	writer := NewJournalWriter(project)
	writer.MarkServiceRunning(observedServiceRuntime(project.Services[0]), state.OperationCreate, types.StepAWSServiceDeployStart)

	journal := project.Services[0].AWS.DeployJournal
	if got := journal.Resources[types.ResourceKeyServiceTG].ARN; got != "arn:tg" {
		t.Fatalf("target group ARN = %q, want arn:tg", got)
	}
}

func TestMarkServiceRunningDeleteStartsWithoutJournalResources(t *testing.T) {
	project := testObserved(&types.Project{
		Services: []types.Service{
			{
				ID: "srv-test",
				State: types.ServiceState{
					DeployJournal: &state.AWSDeployJournal{
						Resources: map[string]state.AWSDeployResource{
							"aws.service.target_group":   {ARN: "arn:tg"},
							"aws.service.security_group": {ID: "sg-1"},
						},
					},
				},
			},
		},
	})
	writer := NewJournalWriter(project)

	writer.MarkServiceRunning(observedServiceRuntime(project.Services[0]), state.OperationDelete, "aws.service.delete.start")

	journal := project.Services[0].AWS.DeployJournal
	if journal == nil {
		t.Fatal("expected journal to be initialized")
	}
	if len(journal.Resources) != 0 {
		t.Fatalf("expected delete journal to start without copied resources, got %+v", journal.Resources)
	}
}

func TestMarkNetworkRunningDeleteStartsWithoutJournalResources(t *testing.T) {
	project := testObserved(&types.Project{
		Network: &types.Network{
			State: types.NetworkState{
				AWS: &types.NetworkStateAWS{
					DeployJournal: &state.AWSDeployJournal{
						Resources: map[string]state.AWSDeployResource{
							types.ResourceKeyNATEIPAt(0): {ID: "eipalloc-stale"},
						},
					},
				},
			},
		},
	})
	writer := NewJournalWriter(project)
	writer.MarkRunning(nil, state.OperationDelete, types.StepAWSDeleteStart)

	journal := project.Network.AWS.DeployJournal
	if journal == nil {
		t.Fatal("expected journal")
	}
	if len(journal.Resources) != 0 {
		t.Fatalf("expected delete journal to start without copied resources, got %+v", journal.Resources)
	}
}

func TestUpdateServiceStateAfterDeployFailure_UsesDeployerSnapshot(t *testing.T) {
	service := types.Service{
		ID: "srv-test",
		State: types.ServiceState{
			DeployJournal: &state.AWSDeployJournal{
				Resources: map[string]state.AWSDeployResource{
					types.ResourceKeyServiceTG: {ARN: "arn:tg-stale"},
				},
			},
		},
	}
	o := &Orchestrator{
		StateProject: testObserved(&types.Project{Services: []types.Service{service}}),
	}
	attachTestWorkspace(o, nil)
	snapshot := &ServiceDeployment{
		Provider:  "aws",
		ServiceID: "srv-test",
		Resources: map[string]string{
			types.ResourceKeyServiceSG: "sg-good",
		},
	}

	o.updateServiceStateAfterDeployFailure(service, fmt.Errorf("deploy failed"), snapshot)

	journal := o.StateProject.Services[0].AWS.DeployJournal
	if journal == nil {
		t.Fatal("expected journal")
	}
	if _, ok := journal.Resources[types.ResourceKeyServiceTG]; ok {
		t.Fatal("expected stale target group omitted from failure journal when snapshot excludes it")
	}
	if journal.Resources[types.ResourceKeyServiceSG].ID != "sg-good" {
		t.Fatalf("security group resource = %+v", journal.Resources[types.ResourceKeyServiceSG])
	}
}

func TestRecordServiceStepEventDeployCompleteCompactsWhenActive(t *testing.T) {
	project := testObserved(&types.Project{
		Services: []types.Service{{
			ID: "srv-1",
			State: types.ServiceState{
				Status: state.ServiceStatusActive,
			},
		}},
	})
	writer := NewJournalWriter(project)
	writer.MarkServiceRunning(observedServiceRuntime(project.Services[0]), state.OperationCreate, types.StepAWSServiceDeployStart)

	journal := project.Services[0].AWS.DeployJournal
	journal.Resources = map[string]state.AWSDeployResource{
		types.ResourceKeyServiceASG: {Name: "asg-1"},
	}
	project.Services[0].AWS.DeployJournal = journal

	err := writer.RecordServiceStepEvent("srv-1", state.OperationCreate, deployment.StepEvent{
		StepKey: types.StepAWSServiceDeployComplete,
		Status:  state.StatusSuccess,
	})
	if err != nil {
		t.Fatalf("RecordServiceStepEvent: %v", err)
	}

	got := project.Services[0].AWS.DeployJournal
	if !statejournal.IsCompact(got) {
		t.Fatalf("expected compact journal, got %+v", got)
	}
	if got.Resources[types.ResourceKeyServiceASG].Name != "asg-1" {
		t.Fatalf("resources = %+v", got.Resources)
	}
}

func TestRecordServiceStepEventDeployCompleteRetainsStepsWhileDeploying(t *testing.T) {
	project := testObserved(&types.Project{
		Services: []types.Service{{
			ID: "srv-1",
			State: types.ServiceState{
				Status: state.ServiceStatusDeploying,
			},
		}},
	})
	writer := NewJournalWriter(project)
	writer.MarkServiceRunning(observedServiceRuntime(project.Services[0]), state.OperationCreate, types.StepAWSServiceDeployStart)

	err := writer.RecordServiceStepEvent("srv-1", state.OperationCreate, deployment.StepEvent{
		StepKey: types.StepAWSServiceWaitReady,
		Status:  state.StatusSuccess,
	})
	if err != nil {
		t.Fatalf("RecordServiceStepEvent wait_ready: %v", err)
	}
	err = writer.RecordServiceStepEvent("srv-1", state.OperationCreate, deployment.StepEvent{
		StepKey: types.StepAWSServiceDeployComplete,
		Status:  state.StatusSuccess,
	})
	if err != nil {
		t.Fatalf("RecordServiceStepEvent deploy_complete: %v", err)
	}

	got := project.Services[0].AWS.DeployJournal
	if statejournal.IsCompact(got) {
		t.Fatalf("expected full journal while DEPLOYING, got compact %+v", got)
	}
	if got.Status != state.StatusSuccess {
		t.Fatalf("journal status = %q", got.Status)
	}
}

func TestUpdateServiceStateAfterDeployCompactsJournal(t *testing.T) {
	service := types.Service{
		ID: "srv-test",
		State: types.ServiceState{
			Status: state.ServiceStatusDeploying,
			DeployJournal: &state.AWSDeployJournal{
				Attempt:   1,
				StartedAt: "2026-01-01T00:00:00Z",
				Steps: map[string]state.Step{
					types.StepAWSServiceWaitReady: {Status: state.StatusSuccess},
				},
			},
		},
	}
	o := &Orchestrator{
		Project:      &types.Project{Services: []types.Service{service}},
		StateProject: testObserved(&types.Project{Services: []types.Service{service}}),
	}
	attachTestWorkspace(o, nil)
	deployment := &ServiceDeployment{
		ServiceID: "srv-test",
		UpdatedAt: "2026-01-02T00:00:00Z",
		Resources: map[string]string{
			types.ResourceKeyServiceASG: "asg-1",
		},
	}

	o.updateServiceStateAfterDeploy(0, service, deployment)

	got := o.StateProject.Services[0].AWS.DeployJournal
	if !statejournal.IsCompact(got) {
		t.Fatalf("expected compact journal, got %+v", got)
	}
	if o.StateProject.Services[0].Status != state.ServiceStatusActive {
		t.Fatalf("status = %q", o.StateProject.Services[0].Status)
	}
	if got.Resources[types.ResourceKeyServiceASG].Name != "asg-1" {
		t.Fatalf("resources = %+v", got.Resources)
	}
}

func TestUpdateServiceStateAfterDeployRecordsReconciledLogging(t *testing.T) {
	off := false
	service := types.Service{
		ID: "srv-test",
		Plan: types.ServiceConfig{
			Logging: plantypes.ServiceLogging{Usage: plantypes.UsageLogging{Enabled: &off, RetentionDays: 30}},
		},
		State: types.ServiceState{Status: state.ServiceStatusDeploying},
	}
	o := &Orchestrator{
		Project:      &types.Project{Services: []types.Service{service}},
		StateProject: testObserved(&types.Project{Services: []types.Service{service}}),
	}
	attachTestWorkspace(o, nil)

	o.updateServiceStateAfterDeploy(0, service, &ServiceDeployment{ServiceID: "srv-test", UpdatedAt: "2026-01-02T00:00:00Z"})

	got := o.StateProject.Services[0].AWS.ReconciledLogging
	want := state.ServiceReconciledLogging{UsageEnabled: false, UsageRetentionDays: 30}
	if got == nil || *got != want {
		t.Fatalf("ReconciledLogging = %+v, want %+v", got, want)
	}
}

func TestUpdateServiceStateAfterDeployPreservesObservedAuth(t *testing.T) {
	t.Chdir(t.TempDir())
	service := types.Service{ID: "srv-test", State: types.ServiceState{Status: state.ServiceStatusDeploying}}
	observed := service
	observed.State.ReconciledAuthManifest = &state.ServiceReconciledAuthManifest{Fingerprint: "current", Revision: 3}
	stateOnly := types.Service{ID: "srv-only", State: types.ServiceState{Status: state.ServiceStatusActive}}
	repo := repository.New()
	o := &Orchestrator{
		Project:      &types.Project{ID: "prj-test1234", Services: []types.Service{service}},
		StateProject: testObserved(&types.Project{ID: "prj-test1234", Services: []types.Service{observed, stateOnly}}),
	}
	attachTestWorkspace(o, repo)
	o.updateServiceStateAfterDeploy(0, service, &ServiceDeployment{ServiceID: service.ID, UpdatedAt: "2026-01-02T00:00:00Z"})
	for _, project := range []*types.Project{o.RuntimeObservedProject(), o.Project} {
		got := project.Services[0].State.ReconciledAuthManifest
		if got == nil || got.Fingerprint != "current" || got.Revision != 3 {
			t.Fatalf("observed authentication reconciliation was lost: %+v", got)
		}
	}
	if err := o.WriteObservedState(); err != nil {
		t.Fatal(err)
	}
	reloaded, err := repo.ReadState()
	if err != nil {
		t.Fatal(err)
	}
	if len(reloaded.Services) != 2 || reloaded.Services[0].AWS == nil || reloaded.Services[0].AWS.ReconciledAuthManifest == nil || reloaded.Services[0].AWS.ReconciledAuthManifest.Revision != 3 || reloaded.Services[1].ID != "srv-only" {
		t.Fatalf("reloaded state lost authentication or state-only service: %+v", reloaded.Services)
	}
}
