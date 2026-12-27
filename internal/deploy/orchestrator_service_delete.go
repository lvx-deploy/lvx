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
	"bufio"
	"context"
	"fmt"
	"lvx-deploy/internal/deploy/deployment"
	"lvx-deploy/internal/servicebind"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/state"
	"os"
	"strings"
	"time"
)

// ASG delete watch timing. Tests may override.
var (
	serviceASGDeletePollInterval = 15 * time.Second
	serviceASGDeleteWatchTimeout = 20 * time.Minute
)

func (o *Orchestrator) collectDeletingServices() []types.Service {
	var out []types.Service
	for i := range o.Project.Services {
		srv := o.Project.Services[i]
		if srv.OnDeploy == common.ActionDelete {
			out = append(out, o.serviceFromStateOrPlan(srv))
		}
	}
	return out
}

// shouldWaitForASGDelete reports whether deploy should block on ASG teardown.
// Unlike bootstrap auto mode, delete waits for any count unless --no-wait-services
// (ServiceWaitNever): fan-out makes multi-service wait ~one ASG drain.
func (o *Orchestrator) shouldWaitForASGDelete(count int) bool {
	if count <= 0 {
		return false
	}
	return o.ServiceWaitPolicy != ServiceWaitNever
}

func (o *Orchestrator) attachServiceDeleteObserver(ctx context.Context, service types.Service, deployer ServiceDeployer) {
	if observable, ok := deployer.(StepObservableServiceDeployer); ok {
		observable.SetDeployStepObserver(func(event deployment.StepEvent) error {
			o.renderer.OnServiceDeleteStepEvent(event)
			if err := o.updateServiceJournalFromStepEvent(service.ID, state.OperationDelete, event); err != nil {
				return err
			}
			return o.persistStateOnFailure()
		})
	}
}

func (o *Orchestrator) serviceASGName(service types.Service) string {
	projectID := ""
	if o.Project != nil {
		projectID = o.Project.ID
	}
	return ServiceASGName(projectID, service.ID, service.State.DeployJournal)
}

func (o *Orchestrator) serviceSecurityGroupID(service types.Service) string {
	if service.State.DeployJournal == nil || service.State.DeployJournal.Resources == nil {
		return ""
	}
	if r, ok := service.State.DeployJournal.Resources[types.ResourceKeyServiceSG]; ok {
		return r.ID
	}
	return ""
}

func (o *Orchestrator) markServiceDeleting(serviceID string) {
	for i := range o.StateProject.Services {
		if o.StateProject.Services[i].ID == serviceID {
			o.StateProject.Services[i].Status = state.ServiceStatusDeleting
			o.refreshServiceView(serviceID)
			return
		}
	}
}

func (o *Orchestrator) markDeleteASGStepSuccess(serviceID string) {
	now := time.Now().UTC().Format(time.RFC3339)
	for i := range o.StateProject.Services {
		if o.StateProject.Services[i].ID != serviceID {
			continue
		}
		srv := o.StateProject.Services[i]
		if srv.AWS == nil || srv.AWS.DeployJournal == nil {
			return
		}
		journal := cloneDeployJournal(srv.AWS.DeployJournal)
		if journal.Steps == nil {
			journal.Steps = map[string]state.Step{}
		}
		step := journal.Steps[types.StepAWSServiceDeleteASG]
		if step.Status == state.StatusSkipped || step.Status == state.StatusSuccess {
			return
		}
		if step.StartedAt == "" {
			step.StartedAt = now
		}
		step.Status = state.StatusSuccess
		step.CompletedAt = now
		step.UpdatedAt = now
		step.Error = ""
		journal.Steps[types.StepAWSServiceDeleteASG] = step
		journal.CurrentStep = types.StepAWSServiceDeleteASG
		journal.UpdatedAt = now
		journal.Status = state.StatusRunning
		journal.Error = ""
		if journal.Resources != nil {
			delete(journal.Resources, types.ResourceKeyServiceASG)
		}
		srv.AWS.DeployJournal = journal
		o.StateProject.Services[i] = srv
		o.refreshServiceView(serviceID)
		return
	}
}

func (o *Orchestrator) bindServiceDeleteDeployer(ctx context.Context, service types.Service) (types.Service, ServiceDeployer, *ServiceDeployment, error) {
	service = o.serviceFromStateOrPlan(service)
	service, bindErr := servicebind.BindServiceAssets(service, o.Project.Assets)
	if bindErr != nil {
		return service, nil, nil, fmt.Errorf("failed to bind assets for service %s: %w", service.DisplayName(), bindErr)
	}

	cloudProvider, providerErr := o.providerForService(service)
	if providerErr != nil {
		return service, nil, nil, providerErr
	}

	deployer := cloudProvider.ServiceDeployer(serviceProviderSnapshot(service))
	if deployer == nil {
		return service, nil, nil, fmt.Errorf("provider returned no service deployer for %s", service.ID)
	}
	o.attachServiceDeleteObserver(ctx, service, deployer)

	deletionState := o.serviceDeploymentFromState(service)
	if td := o.networkDeploymentForService(service); td != nil {
		if td.Region != "" {
			deletionState.Region = td.Region
		}
		deletionState.ListenerARN = td.ListenerARN
	}
	return service, deployer, deletionState, nil
}

func (o *Orchestrator) initiateServiceASGDeletes(ctx context.Context, services []types.Service) error {
	for _, service := range services {
		o.renderer.OnServiceDeleteStart(service.DisplayName(), service.ID)

		o.markServiceJournalRunning(service, state.OperationDelete, types.StepAWSServiceDeleteStart)
		o.markServiceDeleting(service.ID)
		if persistErr := o.persistStateOnFailure(); persistErr != nil {
			return fmt.Errorf("failed to initialize delete journal for service %s: %w", service.DisplayName(), persistErr)
		}

		srv, deployer, deletionState, err := o.bindServiceDeleteDeployer(ctx, service)
		if err != nil {
			o.updateServiceStateAfterDeleteFailure(service, err, nil)
			if persistErr := o.persistStateOnFailure(); persistErr != nil {
				return fmt.Errorf("failed to initiate delete for service %s: %w (also failed to persist state: %v)", service.DisplayName(), err, persistErr)
			}
			return fmt.Errorf("failed to initiate delete for service %s: %w", service.DisplayName(), err)
		}

		o.setServiceDeleteMode(deployer, ServiceDeleteModeInitiateASG)
		if err := deployer.Delete(ctx, deletionState); err != nil {
			o.updateServiceStateAfterDeleteFailure(srv, err, serviceDeploymentSnapshot(deployer))
			if persistErr := o.persistStateOnFailure(); persistErr != nil {
				return fmt.Errorf("failed to initiate ASG delete for service %s: %w (also failed to persist state: %v)", srv.DisplayName(), err, persistErr)
			}
			return fmt.Errorf("failed to initiate ASG delete for service %s: %w", srv.DisplayName(), err)
		}

		if persistErr := o.persistStateOnFailure(); persistErr != nil {
			return fmt.Errorf("failed to persist ASG delete initiation for service %s: %w", srv.DisplayName(), persistErr)
		}
	}
	return nil
}

func (o *Orchestrator) pollServiceASGDeletionStatuses(ctx context.Context, services []types.Service) ([]deployment.ServiceASGDeletionStatus, bool, error) {
	statuses := make([]deployment.ServiceASGDeletionStatus, 0, len(services))
	allGone := true

	for _, service := range services {
		srv := o.serviceFromStateOrPlan(service)
		st := deployment.ServiceASGDeletionStatus{
			ServiceID:   srv.ID,
			ServiceName: srv.DisplayName(),
			Summary:     "waiting",
		}

		asgName := o.serviceASGName(srv)
		sgID := o.serviceSecurityGroupID(srv)

		provider, err := o.providerForService(srv)
		if err != nil {
			return nil, false, err
		}
		checker, ok := provider.(ServiceASGDeletionChecker)
		if !ok {
			return nil, false, fmt.Errorf("provider for service %s does not support ASG deletion checks", srv.DisplayName())
		}

		snapshot, err := checker.CheckServiceASGDeletion(ctx, o.serviceBootstrapRegion(srv), asgName, sgID)
		if err != nil {
			return nil, false, fmt.Errorf("failed to poll ASG deletion for service %s: %w", srv.DisplayName(), err)
		}

		st.Gone = snapshot.Gone
		st.Instances = snapshot.InstanceCount
		st.Summary = snapshot.Summary
		if !st.Gone {
			allGone = false
		}
		statuses = append(statuses, st)
	}

	return statuses, allGone, nil
}

// watchServiceASGDeletion polls until all service ASGs are gone, the watch times
// out, or the user presses enter. Returns skipped=true when the user detached.
func (o *Orchestrator) watchServiceASGDeletion(ctx context.Context, services []types.Service) (skipped bool, err error) {
	deadline := time.Now().Add(serviceASGDeleteWatchTimeout)

	statuses, allGone, err := o.pollServiceASGDeletionStatuses(ctx, services)
	if err != nil {
		return false, err
	}
	if allGone {
		o.markASGDeletesSucceeded(statuses)
		if err := o.persistStateOnFailure(); err != nil {
			return false, fmt.Errorf("failed to persist completed ASG deletion: %w", err)
		}
		o.renderer.OnASGDeleteComplete()
		return false, nil
	}

	enterCh := make(chan struct{}, 1)
	if StdinIsTerminal() {
		go func() {
			bufio.NewReader(os.Stdin).ReadString('\n') //nolint:errcheck
			select {
			case enterCh <- struct{}{}:
			default:
			}
		}()
	}

	ticker := time.NewTicker(serviceASGDeletePollInterval)
	defer ticker.Stop()

	o.renderer.StartServiceASGDeleteWatch()
	o.renderer.UpdateServiceASGDeleteWatch(statuses)

	for {
		select {
		case <-ctx.Done():
			if userCanceledDeployContext(ctx) {
				o.renderer.EndASGDeleteWatchAfterUserDetach()
				o.noteWatchUserDetach(ctx)
				return true, nil
			}
			o.renderer.EndServiceASGDeleteWatch()
			return false, fmt.Errorf("ASG delete watch canceled: %w", ctx.Err())

		case <-enterCh:
			o.renderer.EndASGDeleteWatchAfterUserDetach()
			o.noteWatchUserDetach(ctx)
			return true, nil

		case <-ticker.C:
			if time.Now().After(deadline) {
				timeoutErr := fmt.Errorf(
					"timed out after %s waiting for ASG deletion: %s",
					serviceASGDeleteWatchTimeout,
					formatASGDeletionStatusSummary(statuses),
				)
				o.renderer.EndServiceASGDeleteWatch()
				o.renderer.OnASGDeleteFailed(timeoutErr.Error())
				return false, timeoutErr
			}

			statuses, allGone, err = o.pollServiceASGDeletionStatuses(ctx, services)
			if err != nil {
				o.renderer.EndServiceASGDeleteWatch()
				o.renderer.OnASGDeleteFailed(err.Error())
				return false, err
			}

			o.renderer.UpdateServiceASGDeleteWatch(statuses)

			if allGone {
				o.renderer.EndServiceASGDeleteWatch()
				o.markASGDeletesSucceeded(statuses)
				if err := o.persistStateOnFailure(); err != nil {
					return false, fmt.Errorf("failed to persist completed ASG deletion: %w", err)
				}
				o.renderer.OnASGDeleteComplete()
				return false, nil
			}
		}
	}
}

func (o *Orchestrator) markASGDeletesSucceeded(statuses []deployment.ServiceASGDeletionStatus) {
	for _, st := range statuses {
		if st.Gone {
			o.markDeleteASGStepSuccess(st.ServiceID)
		}
	}
}

func formatASGDeletionStatusSummary(statuses []deployment.ServiceASGDeletionStatus) string {
	if len(statuses) == 0 {
		return "no status"
	}
	parts := make([]string, 0, len(statuses))
	for _, st := range statuses {
		name := st.ServiceName
		if name == "" {
			name = st.ServiceID
		}
		summary := st.Summary
		if summary == "" {
			summary = "unknown"
		}
		if st.Gone {
			parts = append(parts, fmt.Sprintf("%s deleted", name))
			continue
		}
		parts = append(parts, fmt.Sprintf("%s %s", name, summary))
	}
	return strings.Join(parts, "; ")
}

func (o *Orchestrator) finalizeServiceDeletes(ctx context.Context, services []types.Service) (map[string]struct{}, error) {
	deleted := make(map[string]struct{})

	for _, service := range services {
		srv := o.serviceFromStateOrPlan(service)
		o.renderer.OnServiceDeleteFinalize(srv.DisplayName())

		srv, deployer, deletionState, err := o.bindServiceDeleteDeployer(ctx, srv)
		if err != nil {
			o.updateServiceStateAfterDeleteFailure(service, err, nil)
			if persistErr := o.persistStateOnFailure(); persistErr != nil {
				return deleted, fmt.Errorf("failed to finalize delete for service %s: %w (also failed to persist state: %v)", service.DisplayName(), err, persistErr)
			}
			return deleted, fmt.Errorf("failed to finalize delete for service %s: %w", service.DisplayName(), err)
		}

		o.setServiceDeleteMode(deployer, ServiceDeleteModeFull)
		if err := deployer.Delete(ctx, deletionState); err != nil {
			o.updateServiceStateAfterDeleteFailure(srv, err, serviceDeploymentSnapshot(deployer))
			if persistErr := o.persistStateOnFailure(); persistErr != nil {
				return deleted, fmt.Errorf("failed to delete service %s: %w (also failed to persist state: %v)", srv.DisplayName(), err, persistErr)
			}
			return deleted, fmt.Errorf("failed to delete service %s: %w", srv.DisplayName(), err)
		}

		o.updateServiceStateAfterDeleteSuccess(srv.ID)
		deleted[srv.ID] = struct{}{}
		o.updatePlanAfterServiceDeleteSuccess(map[string]struct{}{srv.ID: {}})
		if persistErr := o.saveProjects(); persistErr != nil {
			return deleted, fmt.Errorf("service %s was deleted but its completed state could not be persisted: %w", srv.DisplayName(), persistErr)
		}
		o.renderer.OnServiceDeleteSuccess(srv.DisplayName())
	}

	return deleted, nil
}

func (o *Orchestrator) failPendingASGDeletes(services []types.Service, statuses []deployment.ServiceASGDeletionStatus, cause error) error {
	pending := make(map[string]struct{}, len(services))
	if len(statuses) == 0 {
		for _, srv := range services {
			pending[srv.ID] = struct{}{}
		}
	} else {
		for _, st := range statuses {
			if !st.Gone {
				pending[st.ServiceID] = struct{}{}
			}
		}
	}
	stepCause := &StepError{StepKey: types.StepAWSServiceDeleteASG, Err: cause}
	for _, service := range services {
		if _, ok := pending[service.ID]; !ok {
			continue
		}
		srv := o.serviceFromStateOrPlan(service)
		o.updateServiceStateAfterDeleteFailure(srv, stepCause, nil)
	}
	if persistErr := o.persistStateOnFailure(); persistErr != nil {
		return fmt.Errorf("%w (also failed to persist state: %v)", cause, persistErr)
	}
	return cause
}

func servicesReadyForDeleteFinalize(services []types.Service, statuses []deployment.ServiceASGDeletionStatus) []types.Service {
	readyIDs := make(map[string]struct{}, len(statuses))
	for _, st := range statuses {
		if st.Gone {
			readyIDs[st.ServiceID] = struct{}{}
		}
	}
	var ready []types.Service
	for _, srv := range services {
		if _, ok := readyIDs[srv.ID]; ok {
			ready = append(ready, srv)
		}
	}
	return ready
}

// runServiceDeletePhase fan-outs ASG ForceDelete, optionally watches until ASGs
// are gone, then finishes LT/rule/TG/SG/IAM/logs teardown per service.
func (o *Orchestrator) runServiceDeletePhase(ctx context.Context) error {
	deleting := o.collectDeletingServices()
	if len(deleting) == 0 {
		return nil
	}

	if err := o.initiateServiceASGDeletes(ctx, deleting); err != nil {
		return err
	}

	if !o.shouldWaitForASGDelete(len(deleting)) {
		o.renderer.OnASGDeleteDetached(len(deleting))
		return nil
	}

	skipped, err := o.watchServiceASGDeletion(ctx, deleting)
	if err != nil {
		statuses, _, pollErr := o.pollServiceASGDeletionStatuses(ctx, deleting)
		if pollErr != nil {
			return o.failPendingASGDeletes(deleting, nil, err)
		}
		if failErr := o.failPendingASGDeletes(deleting, statuses, err); failErr != nil {
			return failErr
		}
		ready := servicesReadyForDeleteFinalize(deleting, statuses)
		if len(ready) > 0 {
			o.markASGDeletesSucceeded(statuses)
			_, finErr := o.finalizeServiceDeletes(ctx, ready)
			if finErr != nil {
				return finErr
			}
		}
		return err
	}
	if skipped {
		return nil
	}

	_, err = o.finalizeServiceDeletes(ctx, deleting)
	return err
}
