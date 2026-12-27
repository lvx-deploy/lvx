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
	"time"

	"lvx-deploy/internal/types/state"
)

func failAssetDeleteJournal(
	journal *state.AWSDeployJournal,
	operation state.Operation,
	startStepKey, deleteCompleteStepKey string,
	cause error,
) *state.AWSDeployJournal {
	now := time.Now().UTC().Format(time.RFC3339)
	if journal == nil {
		journal = beginAssetDeleteJournal(nil, operation, startStepKey, now)
	}
	if journal.Status == state.StatusFailed {
		if cause != nil && journal.Error == "" {
			journal.Error = cause.Error()
		}
		return journal
	}
	stepKey := journal.CurrentStep
	if stepKey == "" {
		stepKey = startStepKey
	}
	errMsg := "asset deletion failed"
	if cause != nil {
		errMsg = cause.Error()
	}
	return recordAssetDeleteStep(
		journal,
		operation,
		stepKey,
		state.StatusFailed,
		errMsg,
		now,
		deleteCompleteStepKey,
	)
}

// beginAssetDeleteJournal returns the running journal written when a model or image delete starts.
func beginAssetDeleteJournal(existing *state.AWSDeployJournal, operation state.Operation, stepKey, now string) *state.AWSDeployJournal {
	attempt := 1
	if existing != nil {
		if existing.Operation == operation && existing.Status == state.StatusRunning {
			if existing.Attempt > 0 {
				attempt = existing.Attempt
			}
		} else if existing.Attempt > 0 {
			attempt = existing.Attempt + 1
		}
	}
	return &state.AWSDeployJournal{
		Version:     1,
		Operation:   operation,
		Attempt:     attempt,
		Status:      state.StatusRunning,
		CurrentStep: stepKey,
		StartedAt:   now,
		UpdatedAt:   now,
		StepOrder:   []string{stepKey},
		Steps: map[string]state.Step{
			stepKey: journalStep(stepKey, now),
		},
		Resources: map[string]state.AWSDeployResource{},
	}
}

// recordAssetDeleteStep returns journal updated for one step event (journal may be nil).
func recordAssetDeleteStep(
	journal *state.AWSDeployJournal,
	operation state.Operation,
	stepKey string,
	status state.Status,
	errMsg, timestamp, deleteCompleteStepKey string,
) *state.AWSDeployJournal {
	now := timestamp
	if now == "" {
		now = time.Now().UTC().Format(time.RFC3339)
	}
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

	step, exists := journal.Steps[stepKey]
	if !exists || step.StartedAt == "" {
		step = journalStep(stepKey, now)
		journal.StepOrder = append(journal.StepOrder, stepKey)
	}

	if !(exists && step.Status == state.StatusSuccess && status == state.StatusSkipped) {
		step.Status = status
	}
	if step.CompletedAt == "" && (status == state.StatusSuccess || status == state.StatusFailed || status == state.StatusSkipped) {
		step.CompletedAt = now
	}
	if errMsg != "" {
		step.Error = errMsg
	}
	step.UpdatedAt = now
	journal.Steps[stepKey] = step

	journal.Operation = operation
	journal.CurrentStep = stepKey
	journal.UpdatedAt = now
	if journal.StartedAt == "" {
		journal.StartedAt = now
	}

	switch status {
	case state.StatusFailed:
		journal.Status = state.StatusFailed
		journal.Error = errMsg
	case state.StatusSuccess:
		journal.Status = state.StatusRunning
		if stepKey == deleteCompleteStepKey {
			journal.Status = state.StatusSuccess
			journal.CompletedAt = now
			journal.Error = ""
		}
	case state.StatusSkipped:
		if journal.Status == "" {
			journal.Status = state.StatusRunning
		}
	default:
		journal.Status = status
	}

	return finalizeDeleteCompleteJournal(
		journal,
		operation,
		deleteCompleteStepKey,
		stepKey,
		status,
	)
}
