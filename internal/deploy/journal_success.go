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
	"lvx-deploy/internal/types/state"
)

type priorJournalMergeMode int

const (
	// priorJournalAttemptOnly copies attempt/startedAt from prior (callers use journalAttemptStartedAt).
	priorJournalAttemptOnly priorJournalMergeMode = iota
	// priorJournalMergeIfSteps copies steps and resources only when prior has step history.
	priorJournalMergeIfSteps
	// priorJournalMergeStepsAndResources copies steps when present and always merges resources.
	priorJournalMergeStepsAndResources
)

func journalAttemptStartedAt(prior *state.AWSDeployJournal, defaultStartedAt string) (attempt int, startedAt string) {
	attempt = 1
	startedAt = defaultStartedAt
	if prior == nil {
		return attempt, startedAt
	}
	if prior.Attempt > 0 {
		attempt = prior.Attempt
	}
	if prior.StartedAt != "" {
		startedAt = prior.StartedAt
	}
	return attempt, startedAt
}

func mergePriorDeployJournal(into, prior *state.AWSDeployJournal, mode priorJournalMergeMode) {
	if into == nil || prior == nil {
		return
	}
	switch mode {
	case priorJournalAttemptOnly:
		return
	case priorJournalMergeIfSteps:
		if len(prior.Steps) == 0 {
			return
		}
		into.Steps = prior.Steps
		into.StepOrder = prior.StepOrder
		mergePriorDeployJournalResources(into, prior)
	case priorJournalMergeStepsAndResources:
		if len(prior.Steps) > 0 {
			into.Steps = prior.Steps
			into.StepOrder = prior.StepOrder
		}
		mergePriorDeployJournalResources(into, prior)
	}
}

func mergePriorDeployJournalResources(into, prior *state.AWSDeployJournal) {
	if prior.Resources == nil {
		return
	}
	for k, v := range prior.Resources {
		if into.Resources == nil {
			into.Resources = map[string]state.AWSDeployResource{}
		}
		if _, ok := into.Resources[k]; !ok {
			into.Resources[k] = v
		}
	}
}

func successJournalSnapshot(
	prior *state.AWSDeployJournal,
	defaultStartedAt string,
	operation state.Operation,
	completeStepKey string,
	updatedAt string,
	resources map[string]state.AWSDeployResource,
	merge priorJournalMergeMode,
) *state.AWSDeployJournal {
	attempt, startedAt := journalAttemptStartedAt(prior, defaultStartedAt)
	journal := &state.AWSDeployJournal{
		Version:     1,
		Operation:   operation,
		Attempt:     attempt,
		Status:      state.StatusSuccess,
		CurrentStep: completeStepKey,
		StartedAt:   startedAt,
		UpdatedAt:   updatedAt,
		CompletedAt: updatedAt,
		Steps: map[string]state.Step{
			completeStepKey: {
				Status:      state.StatusSuccess,
				CompletedAt: updatedAt,
			},
		},
		Resources: resources,
	}
	mergePriorDeployJournal(journal, prior, merge)
	return journal
}

// successJournalFromPrior builds a successful create/rotate journal with a complete
// step stub, optionally merging prior step history and resources, then compacts when eligible.
func successJournalFromPrior(
	prior *state.AWSDeployJournal,
	defaultStartedAt string,
	operation state.Operation,
	completeStepKey string,
	updatedAt string,
	resources map[string]state.AWSDeployResource,
	componentStatus string,
	merge priorJournalMergeMode,
) *state.AWSDeployJournal {
	journal := successJournalSnapshot(
		prior,
		defaultStartedAt,
		operation,
		completeStepKey,
		updatedAt,
		resources,
		merge,
	)
	return finalizeCreateCompleteJournal(
		journal,
		componentStatus,
		operation,
		completeStepKey,
		completeStepKey,
		state.StatusSuccess,
	)
}

func priorJournalFromAttemptStartedAt(attempt int, startedAt string) *state.AWSDeployJournal {
	if attempt <= 1 && startedAt == "" {
		return nil
	}
	return &state.AWSDeployJournal{
		Attempt:   attempt,
		StartedAt: startedAt,
	}
}
