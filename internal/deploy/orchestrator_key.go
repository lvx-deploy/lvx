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
	"fmt"
	"time"

	"lvx-deploy/internal/deploy/deployment"
	"lvx-deploy/internal/servicescaling"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

func keyNeedsDeploy(key types.Key) bool {
	if key.OnDeploy == common.ActionNoop || key.OnDeploy == common.ActionDelete {
		return false
	}
	if key.OnDeploy == common.ActionUpdate {
		return true
	}
	if key.OnDeploy == common.ActionRotate {
		return true
	}
	if key.State.Status == "" {
		return key.OnDeploy == common.ActionCreate
	}
	return key.State.Status != state.KeyStatusActive
}

func keyNeedsDelete(key types.Key) bool {
	return key.OnDeploy == common.ActionDelete
}

func (o *Orchestrator) endpointDeploySuccessInfo(endpoint types.Endpoint, baseURL string) deployment.EndpointDeploySuccessInfo {
	return deployment.EndpointDeploySuccessInfo{
		BaseURL:         baseURL,
		RequiresAuth:    endpoint.RequiresAuth(),
		SuppressTryCurl: o.keyDeployPendingForEndpoint(endpoint.ID) || o.endpointServiceScaledToZero(endpoint),
	}
}

func (o *Orchestrator) keyDeployPendingForEndpoint(endpointID string) bool {
	for _, key := range o.Project.Keys {
		if key.Plan.EndpointID != endpointID {
			continue
		}
		if key.OnDeploy == common.ActionDelete || key.OnDeploy == common.ActionNoop || key.OnDeploy == common.ActionUpdate {
			continue
		}
		if keyNeedsDeploy(key) {
			return true
		}
	}
	return false
}

func (o *Orchestrator) keyDeploySuccessInfo(key types.Key, token string) deployment.KeyDeploySuccessInfo {
	info := deployment.KeyDeploySuccessInfo{
		KeyName: key.DisplayName(),
		Token:   token,
	}
	if token == "" {
		return info
	}
	endpoint, ok := o.endpointByID(key.Plan.EndpointID)
	if !ok || o.endpointServiceScaledToZero(endpoint) {
		return info
	}
	info.EndpointBaseURL = endpointAWSURL(endpoint)
	info.RequiresAuth = endpoint.RequiresAuth()
	return info
}

func (o *Orchestrator) endpointServiceScaledToZero(endpoint types.Endpoint) bool {
	service, err := o.serviceForEndpoint(endpoint)
	return err == nil && servicescaling.ReconciledScaleToZero(service.State.ReconciledScaling)
}

func (o *Orchestrator) endpointByID(id string) (types.Endpoint, bool) {
	if id == "" {
		return types.Endpoint{}, false
	}
	for _, ept := range o.Project.Endpoints {
		if ept.ID == id {
			return o.endpointFromObservedState(ept), true
		}
	}
	if o.StateProject != nil {
		for _, ept := range o.StateProject.Endpoints {
			if ept.ID == id {
				return observedEndpointRuntime(ept), true
			}
		}
	}
	return types.Endpoint{}, false
}

func (o *Orchestrator) hasKeysNeedingDelete() bool {
	if o == nil || o.Project == nil {
		return false
	}
	for _, key := range o.Project.Keys {
		if keyNeedsDelete(key) {
			return true
		}
	}
	if o.ExecutionPlan != nil && len(o.ExecutionPlan.Diff.Keys.ToDestroy) > 0 {
		return true
	}
	return false
}

func (o *Orchestrator) hasKeysNeedingDeploy() bool {
	if o == nil || o.Project == nil {
		return false
	}
	for _, key := range o.Project.Keys {
		if keyNeedsDeploy(key) {
			return true
		}
	}
	return false
}

func (o *Orchestrator) deleteKeys(ctx context.Context) error {
	provider := o.Providers[common.ProviderAWS]

	deletedKeyIDs := make(map[string]struct{})
	for i := range o.Project.Keys {
		key := o.Project.Keys[i]
		if !keyNeedsDelete(key) {
			continue
		}
		keyProvider, capErr := requireCapability[KeyProvider](provider, "API keys")
		if capErr != nil {
			return capErr
		}
		if err := o.deleteOneKey(ctx, keyProvider, i, key); err != nil {
			return err
		}
		deletedKeyIDs[key.ID] = struct{}{}
	}

	if len(deletedKeyIDs) > 0 {
		o.updatePlanAfterKeyDeleteSuccess(deletedKeyIDs)
	}
	return nil
}

func (o *Orchestrator) deleteOneKey(ctx context.Context, provider KeyProvider, planIndex int, key types.Key) error {
	o.renderer.OnKeyDeleteStart(key.DisplayName(), key.ID)
	o.markKeyJournalRunning(key, state.OperationDelete, types.StepAWSKeyDeleteStart)
	if err := o.persistStateOnFailure(); err != nil {
		return fmt.Errorf("failed to initialize delete journal for key %s: %w", key.DisplayName(), err)
	}
	key = o.keyFromObservedState(key)

	if err := provider.DeleteKey(ctx, key, func(event deployment.StepEvent) error {
		o.renderer.OnKeyStepEvent(event)
		if err := o.updateKeyJournalFromStepEvent(key.ID, state.OperationDelete, event); err != nil {
			return err
		}
		return o.persistStateOnFailure()
	}); err != nil {
		o.updateKeyStateAfterDeleteFailure(key, err)
		return o.checkpointFailure(fmt.Errorf("failed to delete key %s: %w", key.DisplayName(), err), fmt.Sprintf("failed to persist key %s delete failure", key.DisplayName()))
	}

	o.updateKeyStateAfterDeleteSuccess(key.ID)
	if persistErr := o.persistStateOnFailure(); persistErr != nil {
		return fmt.Errorf("failed to persist key deletion for %s: %w", key.DisplayName(), persistErr)
	}
	o.renderer.OnKeyDeleteSuccess(key.DisplayName())
	_ = planIndex
	return nil
}

func (o *Orchestrator) deployKeys(ctx context.Context) error {
	provider := o.Providers[common.ProviderAWS]

	for i := range o.Project.Keys {
		key := o.Project.Keys[i]
		if key.OnDeploy == common.ActionDelete || key.OnDeploy == common.ActionNoop {
			continue
		}
		if key.OnDeploy == common.ActionUpdate {
			if err := o.applyKeyMetadataUpdate(i, key); err != nil {
				return err
			}
			continue
		}
		if key.OnDeploy == common.ActionRotate {
			if reason, deferKey := o.keyDeferReason(key); deferKey {
				o.deferKeyDeploy(key, reason)
				continue
			}
			keyProvider, capErr := requireCapability[KeyProvider](provider, "API keys")
			if capErr != nil {
				return capErr
			}
			if err := o.rotateOneKey(ctx, keyProvider, i, key); err != nil {
				return err
			}
			continue
		}
		if !keyNeedsDeploy(key) {
			continue
		}
		if reason, deferKey := o.keyDeferReason(key); deferKey {
			o.deferKeyDeploy(key, reason)
			continue
		}
		keyProvider, capErr := requireCapability[KeyProvider](provider, "API keys")
		if capErr != nil {
			return capErr
		}
		if err := o.deployOneKey(ctx, keyProvider, i, key); err != nil {
			return err
		}
	}
	return nil
}

func (o *Orchestrator) keyDeferReason(key types.Key) (string, bool) {
	endpoint, ok := o.endpointByID(key.Plan.EndpointID)
	if !ok {
		return "", false
	}
	if endpoint.State.Status != state.EndpointStatusWaiting {
		return "", false
	}
	waitingOn := endpoint.State.WaitingOn
	if waitingOn == "" {
		waitingOn = state.EndpointWaitingOnDNSValidation
	}
	return fmt.Sprintf("endpoint %q is waiting on %s", endpoint.DisplayName(), waitingOn), true
}

func (o *Orchestrator) deferKeyDeploy(key types.Key, reason string) {
	o.renderer.OnKeyDeployDeferred(key.DisplayName(), reason)
	o.renderer.TrackDeferredKey(deployment.DeferredKeyAction{
		KeyName: key.DisplayName(),
		Reason:  reason,
	})
}

func (o *Orchestrator) applyKeyMetadataUpdate(planIndex int, key types.Key) error {
	o.renderer.OnKeyDeployStart(key.DisplayName(), key.ID)
	updated := key
	updated.OnDeploy = ""
	updated.State.Status = state.KeyStatusActive
	updated.State.Component = state.ComponentIDName(updated.ID, updated.Plan.Name)
	updated.State.Meta = updated.Meta
	if updated.State.AWS == nil {
		updated.State.AWS = &state.KeyAWS{}
	}
	if existing := findObservedKey(o.StateProject.Keys, updated.ID); existing != nil && existing.AWS != nil {
		updated.State.AWS.SecretARN = existing.AWS.SecretARN
		updated.State.AWS.SecretRevision = existing.AWS.SecretRevision
		updated.State.AWS.DeployJournal = existing.AWS.DeployJournal
	}

	if planIndex >= 0 && planIndex < len(o.Project.Keys) {
		o.Project.Keys[planIndex] = updated
		o.setDesiredKeyAction(updated.ID, updated.OnDeploy)
	}
	o.upsertStateKey(updated)
	o.renderer.OnKeyDeploySuccess(deployment.KeyDeploySuccessInfo{KeyName: key.DisplayName()})
	return nil
}

func (o *Orchestrator) deployOneKey(ctx context.Context, provider KeyProvider, planIndex int, key types.Key) error {
	o.renderer.OnKeyDeployStart(key.DisplayName(), key.ID)
	o.markKeyJournalRunning(key, state.OperationCreate, types.StepAWSKeyDeployStart)
	if err := o.persistStateOnFailure(); err != nil {
		return fmt.Errorf("failed to initialize deploy journal for key %s: %w", key.DisplayName(), err)
	}
	key = o.keyFromObservedState(key)

	deployment, err := provider.DeployKey(ctx, key, func(event deployment.StepEvent) error {
		o.renderer.OnKeyStepEvent(event)
		if err := o.updateKeyJournalFromStepEvent(key.ID, state.OperationCreate, event); err != nil {
			return err
		}
		return o.persistStateOnFailure()
	})
	if err != nil {
		o.updateKeyStateAfterDeployFailure(key, err)
		return o.checkpointFailure(fmt.Errorf("failed to deploy key %s: %w", key.DisplayName(), err), fmt.Sprintf("failed to persist key %s deploy failure", key.DisplayName()))
	}

	o.updateKeyStateAfterSecretWrite(planIndex, state.OperationCreate, deployment)
	if persistErr := o.persistStateOnFailure(); persistErr != nil {
		return fmt.Errorf("failed to persist key state for %s: %w", key.DisplayName(), persistErr)
	}
	o.renderer.OnKeyDeploySuccess(o.keyDeploySuccessInfo(key, deployment.Token))
	return nil
}

func (o *Orchestrator) rotateOneKey(ctx context.Context, provider KeyProvider, planIndex int, key types.Key) error {
	o.renderer.OnKeyRotateStart(key.DisplayName(), key.ID)
	o.markKeyJournalRunning(key, state.OperationRotate, types.StepAWSKeyDeployStart)
	if err := o.persistStateOnFailure(); err != nil {
		return fmt.Errorf("failed to initialize rotate journal for key %s: %w", key.DisplayName(), err)
	}
	key = o.keyFromObservedState(key)

	deployment, err := provider.RotateKey(ctx, key, func(event deployment.StepEvent) error {
		o.renderer.OnKeyStepEvent(event)
		if err := o.updateKeyJournalFromStepEvent(key.ID, state.OperationRotate, event); err != nil {
			return err
		}
		return o.persistStateOnFailure()
	})
	if err != nil {
		o.updateKeyStateAfterRotateFailure(key, err)
		return o.checkpointFailure(fmt.Errorf("failed to rotate key %s: %w", key.DisplayName(), err), fmt.Sprintf("failed to persist key %s rotation failure", key.DisplayName()))
	}

	o.updateKeyStateAfterSecretWrite(planIndex, state.OperationRotate, deployment)
	if persistErr := o.persistStateOnFailure(); persistErr != nil {
		return fmt.Errorf("failed to persist rotated key state for %s: %w", key.DisplayName(), persistErr)
	}
	o.renderer.OnKeyDeploySuccess(o.keyDeploySuccessInfo(key, deployment.Token))
	return nil
}

func (o *Orchestrator) markKeyJournalRunning(key types.Key, operation state.Operation, stepKey string) {
	o.journal.MarkKeyRunning(key, operation, stepKey)
	o.refreshKeyView(key.ID)
}

func (o *Orchestrator) updateKeyJournalFromStepEvent(keyID string, operation state.Operation, event deployment.StepEvent) error {
	if err := o.journal.RecordKeyStepEvent(keyID, operation, event); err != nil {
		return err
	}
	o.refreshKeyView(keyID)
	return nil
}

func (o *Orchestrator) refreshKeyView(keyID string) {
	if o.Project == nil || o.StateProject == nil {
		return
	}
	planned := findStateKey(o.Project.Keys, keyID)
	observed := findObservedKey(o.StateProject.Keys, keyID)
	if planned != nil && observed != nil {
		planned.State = cloneKeyState(*observed)
	}
}

// keyFromObservedState retains desired key configuration while supplying the
// current secret reference and journal to a provider operation.
func (o *Orchestrator) keyFromObservedState(key types.Key) types.Key {
	if observed := findObservedKey(o.StateProject.Keys, key.ID); observed != nil {
		key.State = *observed
	}
	key.Meta.UpdatedAt = copyValue(key.Meta.UpdatedAt)
	key.State = cloneKeyState(key.State)
	return key
}

func (o *Orchestrator) upsertStateKey(key types.Key) {
	for i := range o.StateProject.Keys {
		if o.StateProject.Keys[i].ID == key.ID {
			o.StateProject.Keys[i] = cloneKeyState(key.State)
			o.refreshKeyView(key.ID)
			return
		}
	}
	o.StateProject.Keys = append(o.StateProject.Keys, cloneKeyState(key.State))
	o.refreshKeyView(key.ID)
}

func (o *Orchestrator) updateKeyStateAfterSecretWrite(planIndex int, operation state.Operation, deployment *KeyDeployment) {
	updated := o.Project.Keys[planIndex]
	updated.OnDeploy = ""

	now := time.Now().UTC().Format(time.RFC3339)
	var prior *state.AWSDeployJournal
	var priorSecretRevision int64
	for i := range o.StateProject.Keys {
		if o.StateProject.Keys[i].ID != updated.ID {
			continue
		}
		if aws := o.StateProject.Keys[i].AWS; aws != nil {
			prior = aws.DeployJournal
			priorSecretRevision = aws.SecretRevision
		}
		break
	}

	journal := successJournalFromPrior(
		prior,
		now,
		operation,
		types.StepAWSKeyDeployComplete,
		now,
		map[string]state.AWSDeployResource{
			types.ResourceKeyKeySecret: {
				ARN:    deployment.SecretARN,
				Status: state.ResourceStatusPresent,
			},
		},
		string(state.KeyStatusActive),
		priorJournalMergeIfSteps,
	)

	updated.State = state.Key{
		Component: state.Component{
			ID:   updated.ID,
			Name: updated.Plan.Name,
			Meta: updated.Meta,
		},
		Status: state.KeyStatusActive,
		AWS: &state.KeyAWS{
			SecretARN:      deployment.SecretARN,
			SecretRevision: priorSecretRevision + 1,
			DeployJournal:  journal,
		},
	}

	updatedKey := updated
	o.Project.Keys[planIndex] = updatedKey
	o.setDesiredKeyAction(updatedKey.ID, updatedKey.OnDeploy)
	o.upsertStateKey(updatedKey)
}

func (o *Orchestrator) updateKeyStateAfterRotateFailure(key types.Key, cause error) {
	now := time.Now().UTC().Format(time.RFC3339)
	errMsg := "rotate failed"
	failedAt := types.StepAWSKeyDeployStart
	if cause != nil {
		errMsg = cause.Error()
		var stepErr *StepError
		if errors.As(cause, &stepErr) && stepErr != nil && stepErr.StepKey != "" {
			failedAt = stepErr.StepKey
		}
	}

	failed := key
	for i := range o.StateProject.Keys {
		if o.StateProject.Keys[i].ID == key.ID {
			failed.State = o.StateProject.Keys[i]
			break
		}
	}

	failed.OnDeploy = common.ActionRotate
	failed.State.Status = state.KeyStatusError
	failed.State.Component = state.ComponentIDName(failed.ID, failed.Plan.Name)
	failed.State.Meta = failed.Meta
	if failed.State.AWS == nil {
		failed.State.AWS = &state.KeyAWS{}
	}

	journal := failed.State.AWS.DeployJournal
	if journal == nil {
		journal = &state.AWSDeployJournal{
			Version:   1,
			Operation: state.OperationRotate,
			Attempt:   1,
			StartedAt: now,
			Steps:     map[string]state.Step{},
		}
	}
	journal.Status = state.StatusFailed
	journal.Error = errMsg
	journal.CurrentStep = failedAt
	journal.UpdatedAt = now
	if journal.Steps == nil {
		journal.Steps = map[string]state.Step{}
	}
	step := journal.Steps[failedAt]
	step.Status = state.StatusFailed
	step.Error = errMsg
	step.UpdatedAt = now
	if step.StartedAt == "" {
		step.StartedAt = now
	}
	journal.Steps[failedAt] = step
	failed.State.AWS.DeployJournal = journal

	failedKey := failed
	o.upsertStateKey(failedKey)
	for i := range o.Project.Keys {
		if o.Project.Keys[i].ID == key.ID {
			o.Project.Keys[i].OnDeploy = common.ActionRotate
			o.setDesiredKeyAction(key.ID, common.ActionRotate)
			break
		}
	}
}

func (o *Orchestrator) updateKeyStateAfterDeployFailure(key types.Key, cause error) {
	now := time.Now().UTC().Format(time.RFC3339)
	errMsg := "deploy failed"
	failedAt := types.StepAWSKeyDeployStart
	if cause != nil {
		errMsg = cause.Error()
		var stepErr *StepError
		if errors.As(cause, &stepErr) && stepErr != nil && stepErr.StepKey != "" {
			failedAt = stepErr.StepKey
		}
	}

	failed := key
	for i := range o.StateProject.Keys {
		if o.StateProject.Keys[i].ID == key.ID {
			failed.State = o.StateProject.Keys[i]
			break
		}
	}

	failed.State.Status = state.KeyStatusError
	failed.State.Component = state.ComponentIDName(failed.ID, failed.Plan.Name)
	failed.State.Meta = failed.Meta
	if failed.State.AWS == nil {
		failed.State.AWS = &state.KeyAWS{}
	}

	journal := failed.State.AWS.DeployJournal
	if journal == nil {
		journal = &state.AWSDeployJournal{
			Version:   1,
			Operation: state.OperationCreate,
			Attempt:   1,
			StartedAt: now,
			Steps:     map[string]state.Step{},
		}
	}
	journal.Status = state.StatusFailed
	journal.Error = errMsg
	journal.CurrentStep = failedAt
	journal.UpdatedAt = now
	if journal.Steps == nil {
		journal.Steps = map[string]state.Step{}
	}
	step := journal.Steps[failedAt]
	step.Status = state.StatusFailed
	step.Error = errMsg
	step.UpdatedAt = now
	if step.StartedAt == "" {
		step.StartedAt = now
	}
	journal.Steps[failedAt] = step
	failed.State.AWS.DeployJournal = journal

	failedKey := failed
	o.upsertStateKey(failedKey)
}

func (o *Orchestrator) updateKeyStateAfterDeleteSuccess(keyID string) {
	for i := range o.StateProject.Keys {
		if o.StateProject.Keys[i].ID == keyID {
			o.StateProject.Keys = append(o.StateProject.Keys[:i], o.StateProject.Keys[i+1:]...)
			break
		}
	}
	for i := range o.Project.Keys {
		if o.Project.Keys[i].ID == keyID {
			o.Project.Keys[i].State = state.Key{Component: state.ComponentID(keyID), Status: state.KeyStatusRevoked}
			break
		}
	}
}

func (o *Orchestrator) updateKeyStateAfterDeleteFailure(key types.Key, cause error) {
	now := time.Now().UTC().Format(time.RFC3339)
	errMsg := "delete failed"
	failedAt := types.StepAWSKeyDeleteStart
	if cause != nil {
		errMsg = cause.Error()
		var stepErr *StepError
		if errors.As(cause, &stepErr) && stepErr != nil && stepErr.StepKey != "" {
			failedAt = stepErr.StepKey
		}
	}

	failed := key
	for i := range o.StateProject.Keys {
		if o.StateProject.Keys[i].ID == key.ID {
			failed.State = o.StateProject.Keys[i]
			break
		}
	}

	failed.OnDeploy = common.ActionDelete
	failed.State.Status = state.KeyStatusError
	if failed.State.AWS == nil {
		failed.State.AWS = &state.KeyAWS{}
	}

	journal := failed.State.AWS.DeployJournal
	if journal == nil {
		journal = &state.AWSDeployJournal{
			Version:   1,
			Operation: state.OperationDelete,
			Attempt:   1,
			StartedAt: now,
			Steps:     map[string]state.Step{},
		}
	}
	journal.Status = state.StatusFailed
	journal.Error = errMsg
	journal.CurrentStep = failedAt
	journal.UpdatedAt = now
	if journal.Steps == nil {
		journal.Steps = map[string]state.Step{}
	}
	step := journal.Steps[failedAt]
	step.Status = state.StatusFailed
	step.Error = errMsg
	step.UpdatedAt = now
	if step.StartedAt == "" {
		step.StartedAt = now
	}
	journal.Steps[failedAt] = step
	failed.State.AWS.DeployJournal = journal

	failedKey := failed
	o.upsertStateKey(failedKey)
	for i := range o.Project.Keys {
		if o.Project.Keys[i].ID == key.ID {
			o.Project.Keys[i].OnDeploy = common.ActionDelete
			o.setDesiredKeyAction(key.ID, common.ActionDelete)
			break
		}
	}
}

func findStateKey(keys []types.Key, keyID string) *types.Key {
	for i := range keys {
		if keys[i].ID == keyID {
			return &keys[i]
		}
	}
	return nil
}

func (o *Orchestrator) updatePlanAfterKeyDeleteSuccess(deletedKeyIDs map[string]struct{}) {
	remaining := make([]types.Key, 0, len(o.Project.Keys))
	for _, key := range o.Project.Keys {
		if _, deleted := deletedKeyIDs[key.ID]; deleted {
			continue
		}
		remaining = append(remaining, key)
	}
	o.Project.Keys = remaining
	if o.workspace != nil {
		o.workspace.desired.Keys = removePlanAssetsByID(o.workspace.desired.Keys, deletedKeyIDs, func(k plan.Key) string { return k.ID })
	}
}

func findObservedKey(keys []state.Key, id string) *state.Key {
	for i := range keys {
		if keys[i].ID == id {
			return &keys[i]
		}
	}
	return nil
}
