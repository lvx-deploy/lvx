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

package service

import (
	"context"
	"testing"

	deploymeta "lvx-deploy/internal/deploy/deployment"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/state"
)

func TestInitiateASGDeleteStep_SkipsWhenAuditReady(t *testing.T) {
	d := &Deployer{
		provider: fakeProvider{},
		service:  types.Service{ID: "srv-x"},
		state:    &ServiceDeploymentState{},
	}
	var events []state.Status
	d.SetDeployStepObserver(func(event deploymeta.StepEvent) error {
		events = append(events, event.Status)
		return nil
	})

	err := d.initiateASGDeleteStep(context.Background(), &ServiceAuditResult{
		StepReadiness: map[string]bool{types.StepAWSServiceDeleteASG: true},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 1 || events[0] != state.StatusSkipped {
		t.Fatalf("events=%v", events)
	}
}

func TestSetDeleteMode(t *testing.T) {
	d := NewDeployer(fakeProvider{}, types.Service{ID: "srv-x"}, nil)
	d.SetDeleteMode(deploymeta.ServiceDeleteModeInitiateASG)
	if d.deleteMode != deploymeta.ServiceDeleteModeInitiateASG {
		t.Fatalf("mode=%v", d.deleteMode)
	}
}

func TestDeleteFullMode_SkipsSettledJournalSteps(t *testing.T) {
	now := "2026-08-30T17:21:50Z"
	d := &Deployer{
		provider: fakeProvider{},
		service: types.Service{
			ID: "srv-x",
			State: types.ServiceState{
				DeployJournal: &state.AWSDeployJournal{
					Operation: state.OperationDelete,
					Steps: map[string]state.Step{
						types.StepAWSServiceDeleteStart: {
							Status:    state.StatusRunning,
							StartedAt: now,
						},
						types.StepAWSServiceDeleteASG: {
							Status:      state.StatusSuccess,
							StartedAt:   now,
							CompletedAt: now,
						},
					},
				},
			},
		},
		state: &ServiceDeploymentState{Region: "us-west-2"},
	}
	d.SetDeleteMode(deploymeta.ServiceDeleteModeFull)
	d.auditDeleteServiceFn = func(context.Context, *deploymeta.ServiceDeployment) (*ServiceAuditResult, error) {
		return &ServiceAuditResult{
			StepReadiness: map[string]bool{
				types.StepAWSServiceDeleteASG: false,
				types.StepAWSServiceDeleteLT:  false,
			},
		}, nil
	}
	d.deleteStepsFn = func(*deploymeta.ServiceDeployment) []deployStep {
		return []deployStep{
			{key: types.StepAWSServiceDeleteASG, name: "Delete auto-scaling group", fn: func(context.Context) error {
				t.Fatal("ASG delete should be skipped when journal already succeeded")
				return nil
			}},
			{key: types.StepAWSServiceDeleteLT, name: "Delete launch template", fn: func(context.Context) error {
				return nil
			}},
		}
	}

	var events []deploymeta.StepEvent
	d.SetDeployStepObserver(func(event deploymeta.StepEvent) error {
		events = append(events, event)
		return nil
	})

	if err := d.Delete(context.Background(), nil); err != nil {
		t.Fatal(err)
	}

	for _, event := range events {
		if event.Component != "service" || event.ComponentID != "srv-x" || event.Operation != "DELETE" {
			t.Fatalf("incorrect event context: %+v", event)
		}
	}

	if len(events) != 4 ||
		events[0].StepKey != types.StepAWSServiceDeleteASG || events[0].Status != state.StatusSkipped ||
		events[1].StepKey != types.StepAWSServiceDeleteLT || events[1].Status != state.StatusRunning ||
		events[2].StepKey != types.StepAWSServiceDeleteLT || events[2].Status != state.StatusSuccess ||
		events[3].StepKey != types.StepAWSServiceDeleteComplete {
		t.Fatalf("events=%+v", events)
	}
}

func TestDeleteFullMode_CompactJournalUsesAuditReadiness(t *testing.T) {
	d := &Deployer{
		provider: fakeProvider{},
		service: types.Service{
			ID: "srv-x",
			State: types.ServiceState{
				DeployJournal: &state.AWSDeployJournal{
					Version:   1,
					Operation: state.OperationDelete,
					Status:    state.StatusRunning,
					Resources: map[string]state.AWSDeployResource{
						types.ResourceKeyServiceLT: {ID: "lt-1"},
					},
				},
			},
		},
		state: &ServiceDeploymentState{Region: "us-west-2"},
	}
	d.SetDeleteMode(deploymeta.ServiceDeleteModeFull)
	d.auditDeleteServiceFn = func(context.Context, *deploymeta.ServiceDeployment) (*ServiceAuditResult, error) {
		return &ServiceAuditResult{
			StepReadiness: map[string]bool{
				types.StepAWSServiceDeleteASG: true,
				types.StepAWSServiceDeleteLT:  false,
			},
		}, nil
	}
	d.deleteStepsFn = func(*deploymeta.ServiceDeployment) []deployStep {
		return []deployStep{
			{key: types.StepAWSServiceDeleteASG, name: "Delete auto-scaling group", fn: func(context.Context) error {
				t.Fatal("ASG delete should be skipped via audit when journal has no step history")
				return nil
			}},
			{key: types.StepAWSServiceDeleteLT, name: "Delete launch template", fn: func(context.Context) error {
				return nil
			}},
		}
	}

	var events []deploymeta.StepEvent
	d.SetDeployStepObserver(func(event deploymeta.StepEvent) error {
		events = append(events, event)
		return nil
	})

	if err := d.Delete(context.Background(), nil); err != nil {
		t.Fatal(err)
	}

	if len(events) != 5 ||
		events[0].StepKey != types.StepAWSServiceDeleteStart || events[0].Status != state.StatusRunning ||
		events[1].StepKey != types.StepAWSServiceDeleteASG || events[1].Status != state.StatusSkipped ||
		events[2].StepKey != types.StepAWSServiceDeleteLT || events[2].Status != state.StatusRunning ||
		events[3].StepKey != types.StepAWSServiceDeleteLT || events[3].Status != state.StatusSuccess ||
		events[4].StepKey != types.StepAWSServiceDeleteComplete {
		t.Fatalf("events=%+v", events)
	}
}
