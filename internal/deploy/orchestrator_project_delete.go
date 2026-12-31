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
	"fmt"
	"reflect"
	"time"

	"lvx-deploy/internal/deploy/deployment"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/state"
)

func (o *Orchestrator) deleteProjectShell(ctx context.Context) error {
	if o.ExecutionPlan == nil || !o.ExecutionPlan.HasProjectShellDelete() {
		return nil
	}

	provider, ok := o.Providers[common.ProviderAWS]
	if !ok {
		return fmt.Errorf("AWS provider not initialized for project shell deletion")
	}

	capability, capErr := requireCapability[ProjectShellDeleteProvider](provider, "project shell deletion")
	if capErr != nil {
		return capErr
	}

	o.renderer.OnProjectShellDeleteStart()
	o.markProjectShellJournalRunning(types.StepAWSProjectDeleteStart)
	if err := o.persistStateOnFailure(); err != nil {
		return fmt.Errorf("failed to checkpoint project shell delete start: %w", err)
	}

	sp := cloneObservedProject(*o.StateProject)
	if err := capability.DeleteProjectShell(ctx, &sp, func(event deployment.StepEvent) error {
		o.renderer.OnProjectShellStepEvent(event)
		o.applyProjectShellDeleteState(&sp)
		if err := o.updateProjectShellJournalFromStepEvent(event); err != nil {
			return err
		}
		// The provider keeps mutating its working state between callbacks. Carry
		// the journal forward into that snapshot without replacing its AWS
		// pointer, which the provider may retain while deleting resources.
		if sp.Provider.AWS != nil && o.StateProject.Provider.AWS != nil {
			sp.Provider.AWS.Storage.DeployJournal = cloneDeployJournal(o.StateProject.Provider.AWS.Storage.DeployJournal)
		}
		if err := o.persistStateOnFailure(); err != nil {
			return fmt.Errorf("failed to checkpoint project shell step %s: %w", event.StepKey, err)
		}
		return nil
	}); err != nil {
		return fmt.Errorf("failed to delete project shell: %w", err)
	}

	o.applyProjectShellDeleteState(&sp)
	o.clearImplicitModelPlaceholders()
	o.updatePlanAfterProjectShellDeleteSuccess()
	o.renderer.OnProjectShellDeleteSuccess()
	return nil
}

// Image builds seed model records before launching their workers. If the
// first launch fails, its model can be ERROR while later models still say
// STAGING. Only discard unowned placeholders after shell deletion succeeds.
func (o *Orchestrator) clearImplicitModelPlaceholders() {
	if o.StateProject == nil || o.Project == nil {
		return
	}
	protected := make(map[string]bool)
	for _, model := range o.Project.Assets.Models {
		protected[model.ID] = true
	}
	for _, image := range o.Project.Assets.Images {
		protected[image.ModelID] = true
	}
	for _, image := range o.StateProject.Images {
		protected[image.ModelID] = true
	}
	kept := o.StateProject.Models[:0]
	for _, model := range o.StateProject.Models {
		if model.ID == "" || protected[model.ID] || model.AWS != nil || !implicitModelPlaceholder(model) {
			kept = append(kept, model)
		}
	}
	o.StateProject.Models = kept
}

func implicitModelPlaceholder(model state.Model) bool {
	staging := model.Staging
	switch model.Status {
	case state.ModelStatusError:
		return staging.Status == "" && staging.TaskID == "" && staging.QueueURI == "" && staging.Destination == (common.StagingDestinationS3{})
	case state.ModelStatusStaging:
		// A seed can have an update timestamp. Preserve any other staging
		// evidence, including progress, task details or new fields added later.
		staging.UpdatedAt = nil
		return state.ComponentMetaEmpty(model.Meta) && reflect.ValueOf(staging).IsZero()
	default:
		return false
	}
}

func (o *Orchestrator) applyProjectShellDeleteState(sp *state.Project) {
	if sp == nil {
		return
	}
	o.setObservedProvider(sp.Provider)
}

func (o *Orchestrator) updatePlanAfterProjectShellDeleteSuccess() {
	if o.Project == nil {
		return
	}
	o.Project.OnDeploy = ""
	if o.workspace != nil {
		o.workspace.desired.OnDeploy = ""
	}
}

func (o *Orchestrator) markProjectShellJournalRunning(stepKey string) {
	if o.StateProject == nil {
		return
	}
	o.updateObservedAWS(func(aws *state.ProviderAWS) {
		now := time.Now().UTC().Format(time.RFC3339)
		journal := aws.Storage.DeployJournal
		if journal == nil || journal.Operation != state.OperationDelete {
			journal = &state.AWSDeployJournal{Version: 1, Operation: state.OperationDelete, Attempt: 1, StartedAt: now}
		} else if journal.Status != state.StatusRunning {
			journal.Attempt++
		}
		if journal.Attempt < 1 {
			journal.Attempt = 1
		}
		if journal.Steps == nil {
			journal.Steps = make(map[string]state.Step)
		}
		for _, key := range types.AWSProjectShellDeleteStepOrder {
			if !containsString(journal.StepOrder, key) {
				journal.StepOrder = append(journal.StepOrder, key)
			}
		}
		journal.Status = state.StatusRunning
		journal.CurrentStep = stepKey
		journal.UpdatedAt = now
		journal.CompletedAt = ""
		journal.Error = ""
		journal.Steps[stepKey] = state.Step{Status: state.StatusRunning, StartedAt: now, UpdatedAt: now}
		aws.Storage.DeployJournal = journal
	})
}

func (o *Orchestrator) updateProjectShellJournalFromStepEvent(event deployment.StepEvent) error {
	if o.StateProject == nil || o.StateProject.Provider.AWS == nil {
		return nil
	}
	o.updateObservedAWS(func(aws *state.ProviderAWS) {
		storage := &aws.Storage
		journal := storage.DeployJournal
		if journal == nil {
			journal = &state.AWSDeployJournal{
				Version:   1,
				Operation: state.OperationDelete,
				Attempt:   1,
				Steps:     make(map[string]state.Step),
			}
			storage.DeployJournal = journal
		}

		now := event.Timestamp
		if now == "" {
			now = time.Now().UTC().Format(time.RFC3339)
		}

		journal.CurrentStep = event.StepKey
		journal.UpdatedAt = now
		// Intermediate successes must stay running so normalization does not compact
		// away the evidence needed if a later teardown step fails.
		journal.Status = state.StatusRunning
		if event.Status == state.StatusFailed {
			journal.Status = state.StatusFailed
			journal.Error = event.Error
		}
		if journal.StartedAt == "" {
			journal.StartedAt = now
		}

		step := journal.Steps[event.StepKey]
		if !(step.Status == state.StatusSuccess && event.Status == state.StatusSkipped) {
			step.Status = event.Status
		}
		step.UpdatedAt = now
		if step.StartedAt == "" && event.Status == state.StatusRunning {
			step.StartedAt = now
		}
		if event.Status == state.StatusRunning {
			step.CompletedAt = ""
		}
		if event.Status == state.StatusSuccess || event.Status == state.StatusSkipped || event.Status == state.StatusFailed {
			step.CompletedAt = now
		}
		step.Error = event.Error
		journal.Steps[event.StepKey] = step

		if !containsString(journal.StepOrder, event.StepKey) {
			journal.StepOrder = append(journal.StepOrder, event.StepKey)
		}

		if event.StepKey == types.StepAWSProjectDeleteComplete && event.Status == state.StatusSuccess {
			journal.Status = state.StatusSuccess
			storage.DeployJournal = nil
		}

	})

	return nil
}

func containsString(values []string, target string) bool {
	for _, v := range values {
		if v == target {
			return true
		}
	}
	return false
}
