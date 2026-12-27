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
	"lvx-deploy/internal/types/state"
	"time"

	"lvx-deploy/internal/types"
)

// JournalWriter mutates journal entries within a state project.
// It is the single place that knows how to initialize, update, and complete journals.
// The state project is mutated in place; callers are responsible for persistence.
type JournalWriter struct {
	StateProject *state.Project
	NowFn        func() string
}

// NewJournalWriter returns a JournalWriter tied to the given state project.
func NewJournalWriter(project *state.Project) *JournalWriter {
	return &JournalWriter{
		StateProject: project,
		NowFn:        func() string { return time.Now().UTC().Format(time.RFC3339) },
	}
}

func (w *JournalWriter) now() string { return w.NowFn() }

// MarkRunning initializes (or resumes) a running journal on the network.
// If the network is not yet present in the state project it is created.
func (w *JournalWriter) MarkRunning(network *types.Network, operation state.Operation, stepKey string) {
	now := w.now()

	if w.StateProject.Network.AWS == nil {
		w.StateProject.Network.AWS = &state.NetworkAWS{}
	}
	current := &w.StateProject.Network

	attempt := 1
	if journal := current.AWS.DeployJournal; journal != nil {
		if journal.Operation == operation && journal.Status == state.StatusRunning {
			if journal.Attempt > 0 {
				attempt = journal.Attempt
			}
		} else if journal.Attempt > 0 {
			attempt = journal.Attempt + 1
		}
	}

	resources := map[string]state.AWSDeployResource{}
	if operation != state.OperationDelete {
		if journal := current.AWS.DeployJournal; journal != nil {
			for k, v := range journal.Resources {
				resources[k] = v
			}
		}
	}

	current.AWS.DeployJournal = &state.AWSDeployJournal{
		Version:     1,
		Operation:   operation,
		Attempt:     attempt,
		Status:      state.StatusRunning,
		CurrentStep: stepKey,
		StartedAt:   now,
		UpdatedAt:   now,
		StepOrder:   []string{stepKey},
		Steps: map[string]state.Step{
			stepKey: w.newStep(stepKey, now),
		},
		Resources: resources,
	}
}

// RecordStepEvent applies a step event to the network's journal.
func (w *JournalWriter) RecordStepEvent(_ string, operation state.Operation, event deployment.StepEvent) error {
	if w.StateProject.Network.AWS == nil {
		w.StateProject.Network.AWS = &state.NetworkAWS{}
	}
	network := &w.StateProject.Network
	now := event.Timestamp
	if now == "" {
		now = w.now()
	}

	journal := network.AWS.DeployJournal
	if journal == nil {
		journal = &state.AWSDeployJournal{
			Version:   1,
			Operation: operation,
			Attempt:   1,
			Status:    state.StatusRunning,
			StartedAt: now,
			Steps:     map[string]state.Step{},
		}
	}
	if journal.Steps == nil {
		journal.Steps = map[string]state.Step{}
	}

	step, exists := journal.Steps[event.StepKey]
	if !exists || step.StartedAt == "" {
		step = w.newStep(event.StepKey, now)
		journal.StepOrder = append(journal.StepOrder, event.StepKey)
	}

	// Never downgrade a completed step: success stays success even when the
	// audit determines the resource already exists and emits a skipped event.
	if !(exists && step.Status == state.StatusSuccess && event.Status == state.StatusSkipped) {
		step.Status = event.Status
	}
	if step.CompletedAt == "" && (event.Status == state.StatusSuccess || event.Status == state.StatusFailed || event.Status == state.StatusSkipped) {
		step.CompletedAt = now
	}
	if event.Error != "" {
		step.Error = event.Error
	}
	step.UpdatedAt = now
	journal.Steps[event.StepKey] = step

	journal.Operation = operation
	journal.CurrentStep = event.StepKey
	journal.UpdatedAt = now
	if journal.StartedAt == "" {
		journal.StartedAt = now
	}

	switch event.Status {
	case state.StatusFailed:
		journal.Status = state.StatusFailed
		journal.Error = event.Error
	case state.StatusSuccess:
		journal.Status = state.StatusRunning
		if event.StepKey == types.StepAWSDeployComplete || event.StepKey == types.StepAWSDeleteComplete {
			journal.Status = state.StatusSuccess
			journal.CompletedAt = now
			journal.Error = ""
		}
	case state.StatusSkipped:
		if journal.Status == "" {
			journal.Status = state.StatusRunning
		}
	default:
		journal.Status = event.Status
	}

	if operation == state.OperationDelete && deleteStepStripsJournalResources(event.Status) {
		stripNetworkJournalResourcesForDeleteStep(journal, event.StepKey)
	}

	journal = finalizeCreateCompleteJournal(
		journal,
		string(network.Status),
		operation,
		types.StepAWSDeployComplete,
		event.StepKey,
		event.Status,
	)
	journal = finalizeDeleteCompleteJournal(
		journal,
		operation,
		types.StepAWSDeleteComplete,
		event.StepKey,
		event.Status,
	)

	network.AWS.DeployJournal = journal
	return nil
}

// journalStep builds a step with Ops pre-populated from StepOpTemplates.
func journalStep(stepKey, startedAt string) state.Step {
	step := state.Step{
		Status:    state.StatusRunning,
		StartedAt: startedAt,
	}

	if templates, ok := types.StepOpTemplates[stepKey]; ok {
		step.Ops = make([]state.StepOp, 0, len(templates))
		for _, tmpl := range templates {
			step.Ops = append(step.Ops, state.StepOp{
				Key:    tmpl.Key,
				Label:  tmpl.Label,
				Status: state.StatusPending,
			})
		}
	}

	return step
}

// newStep builds a JournalStep with Ops pre-populated from StepOpTemplates.
func (w *JournalWriter) newStep(stepKey, startedAt string) state.Step {
	return journalStep(stepKey, startedAt)
}

// MarkServiceRunning initializes (or resumes) a running journal on the service.
// If the service is not yet present in the state project it is appended.
func (w *JournalWriter) MarkServiceRunning(service types.Service, operation state.Operation, stepKey string) {
	stateIndex := -1
	current := state.Service{Component: state.Component{ID: service.ID, Name: service.Plan.Name, Meta: service.Meta}, Status: service.State.Status, AWS: &state.ServiceAWS{DeployJournal: service.State.DeployJournal, ReconciledScaling: service.State.ReconciledScaling, ReconciledLogging: service.State.ReconciledLogging, ReconciledAuthManifest: service.State.ReconciledAuthManifest}}
	for i := range w.StateProject.Services {
		if w.StateProject.Services[i].ID == service.ID {
			stateIndex = i
			current = w.StateProject.Services[i]
			break
		}
	}
	if current.AWS == nil {
		current.AWS = &state.ServiceAWS{}
	}
	current.AWS.DeployJournal = beginServiceJournal(current.AWS.DeployJournal, operation, stepKey, w.now())
	if stateIndex >= 0 {
		w.StateProject.Services[stateIndex] = current
		return
	}
	w.StateProject.Services = append(w.StateProject.Services, current)
}

// RecordServiceStepEvent applies a step event to the service's journal.
func (w *JournalWriter) RecordServiceStepEvent(serviceID string, operation state.Operation, event deployment.StepEvent) error {
	for i := range w.StateProject.Services {
		if w.StateProject.Services[i].ID == serviceID {
			now := event.Timestamp
			if now == "" {
				now = w.now()
			}
			current := w.StateProject.Services[i]
			if current.AWS == nil {
				current.AWS = &state.ServiceAWS{}
			}
			current.AWS.DeployJournal = applyServiceJournalEvent(current.AWS.DeployJournal, current.Status, operation, event, now)
			w.StateProject.Services[i] = current
			return nil
		}
	}
	return fmt.Errorf("service %s not found in state while processing deploy step event", serviceID)
}

// MarkEndpointRunning initializes (or resumes) a running journal on the endpoint.
// If the endpoint is not yet present in the state project it is appended.
func (w *JournalWriter) MarkEndpointRunning(endpoint types.Endpoint, operation state.Operation, stepKey string) {
	stateIndex := -1
	current := endpoint.State
	for i := range w.StateProject.Endpoints {
		if w.StateProject.Endpoints[i].ID == endpoint.ID {
			stateIndex = i
			current = w.StateProject.Endpoints[i]
			break
		}
	}
	if current.ID == "" {
		current.Component = state.Component{ID: endpoint.ID, Name: endpoint.Plan.Name, Meta: endpoint.Meta}
	}
	current = beginEndpointJournal(current, operation, stepKey, w.now())
	if stateIndex >= 0 {
		w.StateProject.Endpoints[stateIndex] = current
		return
	}
	w.StateProject.Endpoints = append(w.StateProject.Endpoints, current)
}

// RecordEndpointStepEvent applies a step event to the endpoint's journal.
func (w *JournalWriter) RecordEndpointStepEvent(endpointID string, operation state.Operation, event deployment.StepEvent) error {
	for i := range w.StateProject.Endpoints {
		if w.StateProject.Endpoints[i].ID == endpointID {
			now := event.Timestamp
			if now == "" {
				now = w.now()
			}
			current := w.StateProject.Endpoints[i]
			current = applyEndpointJournalEvent(current, operation, event, now)
			w.StateProject.Endpoints[i] = current
			return nil
		}
	}
	return fmt.Errorf("endpoint %s not found in state while processing deploy step event", endpointID)
}

// MarkKeyRunning initializes (or resumes) a running journal on the key.
func (w *JournalWriter) MarkKeyRunning(key types.Key, operation state.Operation, stepKey string) {
	now := w.now()

	stateIndex := -1
	current := key.State
	for i := range w.StateProject.Keys {
		if w.StateProject.Keys[i].ID == key.ID {
			stateIndex = i
			current = w.StateProject.Keys[i]
			break
		}
	}

	current = beginKeyJournal(current, key, operation, stepKey, now)

	if stateIndex >= 0 {
		w.StateProject.Keys[stateIndex] = current
		return
	}
	w.StateProject.Keys = append(w.StateProject.Keys, current)
}

// RecordKeyStepEvent applies a step event to the key's journal.
func (w *JournalWriter) RecordKeyStepEvent(keyID string, operation state.Operation, event deployment.StepEvent) error {
	stateIndex := -1
	for i := range w.StateProject.Keys {
		if w.StateProject.Keys[i].ID == keyID {
			stateIndex = i
			break
		}
	}
	if stateIndex < 0 {
		return fmt.Errorf("key %s not found in state while processing deploy step event", keyID)
	}

	key := w.StateProject.Keys[stateIndex]

	now := event.Timestamp
	if now == "" {
		now = w.now()
	}

	key = applyKeyJournalEvent(key, operation, event, now)
	w.StateProject.Keys[stateIndex] = key
	return nil
}
