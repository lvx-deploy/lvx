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
	"maps"

	"lvx-deploy/internal/deploy/deployment"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/state"
)

// beginKeyJournal returns a new observed key state without mutating its input.
func beginKeyJournal(current state.Key, desired types.Key, operation state.Operation, stepKey, now string) state.Key {
	current = cloneKeyState(current)
	attempt := 1
	var resources map[string]state.AWSDeployResource
	if current.AWS != nil && current.AWS.DeployJournal != nil {
		journal := current.AWS.DeployJournal
		if journal.Operation == operation && journal.Status == state.StatusRunning {
			if journal.Attempt > 0 {
				attempt = journal.Attempt
			}
		} else if journal.Attempt > 0 {
			attempt = journal.Attempt + 1
		}
		if operation != state.OperationDelete {
			resources = maps.Clone(journal.Resources)
		}
	}
	if resources == nil {
		resources = map[string]state.AWSDeployResource{}
	}
	current.Component = state.ComponentIDName(desired.ID, desired.Plan.Name)
	current.Meta = desired.Meta
	current.Meta.UpdatedAt = copyValue(current.Meta.UpdatedAt)
	if current.AWS == nil {
		current.AWS = &state.KeyAWS{}
	}
	current.AWS.DeployJournal = &state.AWSDeployJournal{
		Version: 1, Operation: operation, Attempt: attempt, Status: state.StatusRunning,
		CurrentStep: stepKey, StartedAt: now, UpdatedAt: now,
		StepOrder: []string{stepKey}, Steps: map[string]state.Step{stepKey: journalStep(stepKey, now)},
		Resources: resources,
	}
	return current
}

// applyKeyJournalEvent updates a detached typed key snapshot.
func applyKeyJournalEvent(current state.Key, operation state.Operation, event deployment.StepEvent, now string) state.Key {
	current = cloneKeyState(current)
	if current.AWS == nil {
		current.AWS = &state.KeyAWS{}
	}

	journal := current.AWS.DeployJournal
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
		step = journalStep(event.StepKey, now)
		journal.StepOrder = append(journal.StepOrder, event.StepKey)
	}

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
		if event.StepKey == types.StepAWSKeyDeployComplete || event.StepKey == types.StepAWSKeyDeleteComplete {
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
		stripKeyJournalResourcesForDeleteStep(journal, event.StepKey)
	}

	journal = finalizeCreateCompleteJournal(
		journal,
		string(current.Status),
		operation,
		types.StepAWSKeyDeployComplete,
		event.StepKey,
		event.Status,
	)
	journal = finalizeDeleteCompleteJournal(
		journal,
		operation,
		types.StepAWSKeyDeleteComplete,
		event.StepKey,
		event.Status,
	)

	current.AWS.DeployJournal = journal
	return current
}
