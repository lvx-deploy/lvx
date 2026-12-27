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
	"lvx-deploy/internal/deploy/deployment"
	"lvx-deploy/internal/statejournal"
	"testing"

	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/state"
)

func TestMarkEndpointRunningPreservesJournalResources(t *testing.T) {
	project := testObserved(&types.Project{
		Endpoints: []types.Endpoint{
			{
				ID: "ept-test",
				State: state.Endpoint{
					AWS: &state.EndpointAWS{
						DeployJournal: &state.AWSDeployJournal{
							Resources: map[string]state.AWSDeployResource{
								types.ResourceKeyEndpointListenerRule: {ARN: "arn:rule"},
							},
						},
					},
				},
			},
		},
	})
	writer := NewJournalWriter(project)
	writer.MarkEndpointRunning(observedEndpointRuntime(project.Endpoints[0]), state.OperationCreate, types.StepAWSEndpointDeployStart)

	journal := project.Endpoints[0].AWS.DeployJournal
	if journal == nil {
		t.Fatal("expected journal")
	}
	if got := journal.Resources[types.ResourceKeyEndpointListenerRule].ARN; got != "arn:rule" {
		t.Fatalf("listener rule ARN = %q", got)
	}
}

func TestMarkEndpointRunningDeleteStartsWithoutJournalResources(t *testing.T) {
	project := testObserved(&types.Project{
		Endpoints: []types.Endpoint{
			{
				ID: "ept-test",
				State: state.Endpoint{
					AWS: &state.EndpointAWS{
						DeployJournal: &state.AWSDeployJournal{
							Resources: map[string]state.AWSDeployResource{
								types.ResourceKeyEndpointListenerRule: {ARN: "arn:rule"},
							},
						},
					},
				},
			},
		},
	})
	writer := NewJournalWriter(project)
	writer.MarkEndpointRunning(observedEndpointRuntime(project.Endpoints[0]), state.OperationDelete, types.StepAWSEndpointDeleteStart)

	journal := project.Endpoints[0].AWS.DeployJournal
	if len(journal.Resources) != 0 {
		t.Fatalf("expected delete journal to start without copied resources, got %+v", journal.Resources)
	}
}

func TestRecordEndpointStepEventDeployCompleteCompacts(t *testing.T) {
	project := testObserved(&types.Project{
		Endpoints: []types.Endpoint{{
			ID: "ept-1",
			State: state.Endpoint{
				Status: state.EndpointStatusActive,
				AWS:    &state.EndpointAWS{},
			},
		}},
	})
	writer := NewJournalWriter(project)
	writer.MarkEndpointRunning(observedEndpointRuntime(project.Endpoints[0]), state.OperationCreate, types.StepAWSEndpointDeployStart)

	journal := project.Endpoints[0].AWS.DeployJournal
	journal.Resources = map[string]state.AWSDeployResource{
		types.ResourceKeyEndpointListenerRule: {ARN: "arn:rule"},
	}
	project.Endpoints[0].AWS.DeployJournal = journal

	err := writer.RecordEndpointStepEvent("ept-1", state.OperationCreate, deployment.StepEvent{
		StepKey: types.StepAWSEndpointDeployComplete,
		Status:  state.StatusSuccess,
	})
	if err != nil {
		t.Fatalf("RecordEndpointStepEvent: %v", err)
	}

	got := project.Endpoints[0].AWS.DeployJournal
	if !statejournal.IsCompact(got) {
		t.Fatalf("expected compact journal, got %+v", got)
	}
	if got.Resources[types.ResourceKeyEndpointListenerRule].ARN != "arn:rule" {
		t.Fatalf("resources = %+v", got.Resources)
	}
}

func TestRecordEndpointStepEvent(t *testing.T) {
	project := testObserved(&types.Project{
		Endpoints: []types.Endpoint{{ID: "ept-1", State: state.Endpoint{AWS: &state.EndpointAWS{}}}},
	})
	writer := NewJournalWriter(project)
	writer.MarkEndpointRunning(observedEndpointRuntime(project.Endpoints[0]), state.OperationCreate, types.StepAWSEndpointDeployStart)

	err := writer.RecordEndpointStepEvent("ept-1", state.OperationCreate, deployment.StepEvent{
		StepKey: types.StepAWSEndpointListenerRuleCreate,
		Status:  state.StatusSuccess,
	})
	if err != nil {
		t.Fatalf("RecordEndpointStepEvent: %v", err)
	}
	journal := project.Endpoints[0].AWS.DeployJournal
	step, ok := journal.Steps[types.StepAWSEndpointListenerRuleCreate]
	if !ok || step.Status != state.StatusSuccess {
		t.Fatalf("step status=%v ok=%v", step.Status, ok)
	}
}

func TestNewEndpointJournalRecordsEventsWithTypedIdentity(t *testing.T) {
	project := &state.Project{}
	writer := NewJournalWriter(project)
	endpoint := types.Endpoint{ID: "ept-new", Plan: types.EndpointConfig{Name: "api"}}
	writer.MarkEndpointRunning(endpoint, state.OperationCreate, types.StepAWSEndpointDeployStart)
	if len(project.Endpoints) != 1 || project.Endpoints[0].ID != endpoint.ID {
		t.Fatalf("missing state identity: %+v", project.Endpoints)
	}
	if err := writer.RecordEndpointStepEvent(endpoint.ID, state.OperationCreate, deployment.StepEvent{StepKey: types.StepAWSEndpointVerifyService, Status: state.StatusRunning}); err != nil {
		t.Fatal(err)
	}
}
