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
	"strings"
	"time"

	deployevent "lvx-deploy/internal/deploy/deployment"
	"lvx-deploy/internal/httprouting"
	"lvx-deploy/internal/repository"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

// deleteEndpoints tears down endpoints planned for deletion before service deletes.
func (o *Orchestrator) deleteEndpoints(ctx context.Context) error {
	var deleting []types.Endpoint
	for _, endpoint := range o.Project.Endpoints {
		if endpointNeedsDelete(endpoint) {
			deleting = append(deleting, endpoint)
		}
	}
	for _, endpoint := range deleting {
		if err := o.deleteOneEndpoint(ctx, endpoint); err != nil {
			return err
		}
	}
	return nil
}

// deployEndpoints deploys endpoint components (HTTP/HTTPS routing on the shared ALB).
func (o *Orchestrator) deployEndpoints(ctx context.Context) error {
	if err := o.ensureNetworkEdgeReadyForEndpointDeploy(); err != nil {
		for _, endpoint := range o.Project.Endpoints {
			if endpointNeedsDeploy(endpoint) || o.endpointNeedsRoutingInfraDeploy(endpoint) {
				return err
			}
		}
	}

	for i := range o.Project.Endpoints {
		endpoint := o.Project.Endpoints[i]
		if endpoint.OnDeploy == common.ActionDelete || endpoint.OnDeploy == common.ActionNoop {
			continue
		}
		if o.endpointNeedsMetadataOnlyUpdate(endpoint) {
			if err := o.applyEndpointMetadataUpdate(i, endpoint); err != nil {
				return err
			}
			continue
		}
		if o.endpointNeedsPreServiceRoutingDeploy(endpoint) &&
			httprouting.EndpointEdgeRoutingCurrent(o.observedRuntimeNetwork(), o.runtimeEndpoint(endpoint)) {
			continue
		}
		if !endpointNeedsDeploy(endpoint) && !o.endpointNeedsRoutingInfraDeploy(endpoint) {
			continue
		}
		current := o.endpointFromObservedState(endpoint)
		retryCutover := endpoint.OnDeploy == common.ActionUpdate && current.State.Status != state.EndpointStatusActive &&
			current.State.AWS != nil && len(current.State.AWS.CutoverPreviousServices) > 0
		if o.endpointNeedsServiceTargetRetarget(endpoint) || retryCutover {
			if err := o.prepareEndpointAuthCutover(ctx, endpoint); err != nil {
				return err
			}
		}
		if err := o.deployOneEndpoint(ctx, i, endpoint); err != nil {
			return err
		}
	}
	return nil
}

func (o *Orchestrator) applyEndpointMetadataUpdate(planIndex int, endpoint types.Endpoint) error {
	o.renderer.OnEndpointDeployStart(endpoint.DisplayName(), endpoint.ID, common.ActionUpdate)
	updated := o.endpointFromObservedState(endpoint)
	updated.OnDeploy = ""
	if planIndex >= 0 && planIndex < len(o.Project.Endpoints) {
		o.Project.Endpoints[planIndex] = updated
		o.setDesiredEndpointAction(updated.ID, updated.OnDeploy)
	}

	o.refreshEndpointView(updated.ID)
	o.renderer.OnEndpointDeploySuccess(updated.DisplayName(), o.endpointDeploySuccessInfo(updated, endpointAWSURL(updated)), common.ActionUpdate)
	return nil
}

func endpointAWSURL(endpoint types.Endpoint) string {
	return DeriveEndpointBaseURL(endpoint)
}

func coalesceEndpointBaseURL(deploymentURL string, endpoint types.Endpoint) string {
	if u := strings.TrimSpace(deploymentURL); u != "" {
		return u
	}
	return DeriveEndpointBaseURL(endpoint)
}

func (o *Orchestrator) deleteOneEndpoint(ctx context.Context, endpoint types.Endpoint) error {
	o.renderer.OnEndpointDeleteStart(endpoint.DisplayName(), endpoint.ID)
	o.markEndpointDeleting(endpoint.ID)
	o.markEndpointJournalRunning(endpoint, state.OperationDelete, types.StepAWSEndpointDeleteStart)
	if err := o.persistStateOnFailure(); err != nil {
		return fmt.Errorf("failed to initialize delete journal for endpoint %s: %w", endpoint.DisplayName(), err)
	}
	endpoint = o.endpointFromObservedState(endpoint)

	service, _ := o.serviceForEndpoint(endpoint) // best-effort; delete can proceed via tags
	provider, err := o.providerForEndpoint(service)
	if err != nil {
		o.updateEndpointStateAfterDeleteFailure(endpoint, err, nil)
		return o.checkpointFailure(fmt.Errorf("failed to delete endpoint %s: %w", endpoint.DisplayName(), err), fmt.Sprintf("failed to persist endpoint %s delete failure", endpoint.DisplayName()))
	}

	deployer := provider.EndpointDeployer(endpoint, service)
	if deployer == nil {
		return fmt.Errorf("provider returned no endpoint deployer for %s", endpoint.ID)
	}
	networkWork := o.observedRuntimeNetwork()
	if binder, ok := deployer.(NetworkBindingEndpointDeployer); ok && networkWork != nil {
		binder.BindNetwork(networkWork)
	}
	o.attachEndpointDeleteObserver(ctx, endpoint, deployer, networkWork)

	deployment := o.endpointDeploymentForDelete(endpoint)
	err = deployer.Delete(ctx, deployment)
	o.applyEndpointNetwork(networkWork)
	if err != nil {
		o.updateEndpointStateAfterDeleteFailure(endpoint, err, endpointDeploymentSnapshot(deployer))
		return o.checkpointFailure(fmt.Errorf("failed to delete endpoint %s: %w", endpoint.DisplayName(), err), fmt.Sprintf("failed to persist endpoint %s delete failure", endpoint.DisplayName()))
	}

	o.refreshNetworkView()
	o.updateEndpointStateAfterDeleteSuccess(endpoint.ID)
	o.updatePlanAfterEndpointDeleteSuccess(map[string]struct{}{endpoint.ID: {}})
	if persistErr := o.saveProjects(); persistErr != nil {
		return fmt.Errorf("failed to persist endpoint deletion for %s: %w", endpoint.DisplayName(), persistErr)
	}
	o.renderer.OnEndpointDeleteSuccess(endpoint.DisplayName())
	return nil
}

func (o *Orchestrator) endpointDeploymentForDelete(endpoint types.Endpoint) *EndpointDeployment {
	deployment := &EndpointDeployment{
		Provider:           "aws",
		EndpointID:         endpoint.ID,
		EndpointName:       endpoint.DisplayName(),
		ReleaseCertificate: o.shouldReleaseEndpointCertificate(endpoint),
		Resources:          map[string]string{},
	}
	if aws := endpoint.State.AWS; aws != nil {
		deployment.ListenerARN = aws.ListenerARN
		deployment.ListenerRuleARN = aws.ListenerRuleARN
		deployment.CertificateARN = aws.CertificateARN
		deployment.Hostname = aws.Hostname
		deployment.TargetGroupARN = aws.TargetGroupARN
		deployment.URL = aws.URL
		deployment.PathPrefix = aws.PathPrefix
		deployment.TargetHostname = aws.TargetHostname
		if aws.DeployJournal != nil && aws.DeployJournal.Resources != nil {
			for k, v := range aws.DeployJournal.Resources {
				if v.ARN != "" {
					deployment.Resources[k] = v.ARN
				}
			}
		}
	}
	if deployment.Hostname == "" {
		deployment.Hostname = strings.TrimSpace(strings.ToLower(endpoint.Plan.Hostname))
	}
	if net := o.networkDeploymentFromState(o.observedRuntimeNetwork()); net != nil {
		deployment.Region = net.Region
		if net.ListenerHTTPSARN != "" {
			deployment.Resources[types.ResourceKeyListenerHTTPS] = net.ListenerHTTPSARN
		}
		if arn := net.Resources["load_balancer_arn"]; arn != "" {
			deployment.Resources["load_balancer_arn"] = arn
		}
	}
	return deployment
}

func (o *Orchestrator) shouldReleaseEndpointCertificate(endpoint types.Endpoint) bool {
	hostname := strings.TrimSpace(strings.ToLower(endpoint.Plan.Hostname))
	if hostname == "" && endpoint.State.AWS != nil {
		hostname = strings.TrimSpace(strings.ToLower(endpoint.State.AWS.Hostname))
	}
	if hostname == "" {
		return false
	}
	return !hostnameUsedByOtherLiveEndpoints(hostname, endpoint.ID, o.endpointPeersForCertRefcount())
}

func (o *Orchestrator) endpointPeersForCertRefcount() []types.Endpoint {
	byID := make(map[string]types.Endpoint)
	for _, e := range o.Project.Endpoints {
		byID[e.ID] = e
	}
	for _, e := range o.StateProject.Endpoints {
		if _, ok := byID[e.ID]; !ok {
			byID[e.ID] = observedEndpointRuntime(e)
		}
	}
	out := make([]types.Endpoint, 0, len(byID))
	for _, e := range byID {
		out = append(out, e)
	}
	return out
}

// hostnameUsedByOtherLiveEndpoints reports whether any endpoint other than selfID
// still uses hostname after this deploy (excludes on_deploy: DELETE peers).
func hostnameUsedByOtherLiveEndpoints(hostname, selfID string, endpoints []types.Endpoint) bool {
	hostname = strings.TrimSpace(strings.ToLower(hostname))
	if hostname == "" {
		return false
	}
	for _, e := range endpoints {
		if e.ID == selfID || e.OnDeploy == common.ActionDelete {
			continue
		}
		h := strings.TrimSpace(strings.ToLower(e.Plan.Hostname))
		if h == "" && e.State.AWS != nil {
			h = strings.TrimSpace(strings.ToLower(e.State.AWS.Hostname))
		}
		if h == hostname {
			return true
		}
	}
	return false
}

func (o *Orchestrator) markEndpointDeleting(endpointID string) {
	for i := range o.StateProject.Endpoints {
		if o.StateProject.Endpoints[i].ID == endpointID {
			o.StateProject.Endpoints[i].Status = state.EndpointStatusDeleting
			o.refreshEndpointView(endpointID)
			return
		}
	}
}

func (o *Orchestrator) attachEndpointDeleteObserver(ctx context.Context, endpoint types.Endpoint, deployer EndpointDeployer, network *types.Network) {
	observable, ok := deployer.(StepObservableEndpointDeployer)
	if !ok {
		return
	}
	observable.SetDeployStepObserver(func(event deployevent.StepEvent) error {
		o.applyEndpointNetwork(network)
		o.renderer.OnEndpointDeleteStepEvent(event)
		if err := o.updateEndpointJournalFromStepEvent(endpoint.ID, state.OperationDelete, event); err != nil {
			return err
		}
		return o.persistStateOnFailure()
	})
}

func (o *Orchestrator) updateEndpointStateAfterDeleteSuccess(endpointID string) {
	for i := range o.StateProject.Endpoints {
		if o.StateProject.Endpoints[i].ID == endpointID {
			o.StateProject.Endpoints = append(o.StateProject.Endpoints[:i], o.StateProject.Endpoints[i+1:]...)
			return
		}
	}
}

func (o *Orchestrator) updatePlanAfterEndpointDeleteSuccess(deletedIDs map[string]struct{}) {
	if len(deletedIDs) == 0 {
		return
	}
	remaining := make([]types.Endpoint, 0, len(o.Project.Endpoints))
	for _, ept := range o.Project.Endpoints {
		if _, deleted := deletedIDs[ept.ID]; deleted {
			continue
		}
		remaining = append(remaining, ept)
	}
	o.Project.Endpoints = remaining
	if o.workspace != nil {
		o.workspace.desired.Endpoints = removePlanAssetsByID(o.workspace.desired.Endpoints, deletedIDs, func(e plan.Endpoint) string { return e.ID })
	}
}

func (o *Orchestrator) updateEndpointStateAfterDeleteFailure(endpoint types.Endpoint, cause error, journalDeployment *EndpointDeployment) {
	now := time.Now().UTC().Format(time.RFC3339)
	errMsg := "delete failed"
	failedAt := types.StepAWSEndpointDeleteStart
	if cause != nil {
		errMsg = cause.Error()
		var stepErr *StepError
		if errors.As(cause, &stepErr) && stepErr != nil && stepErr.StepKey != "" {
			failedAt = stepErr.StepKey
		}
	}

	stateIndex := -1
	for i := range o.StateProject.Endpoints {
		if o.StateProject.Endpoints[i].ID == endpoint.ID {
			stateIndex = i
			break
		}
	}

	failed := endpoint
	if stateIndex >= 0 {
		failed = observedEndpointRuntime(o.StateProject.Endpoints[stateIndex])
	}

	// Keep on_deploy: DELETE so retries continue.
	failed.OnDeploy = common.ActionDelete
	failed.State.Status = state.EndpointStatusError
	failed.State.WaitingOn = ""
	failed.State.ID = endpoint.ID
	if failed.State.AWS == nil {
		failed.State.AWS = &state.EndpointAWS{}
	}

	attempt := 1
	startedAt := now
	if failed.State.AWS.DeployJournal != nil {
		journal := failed.State.AWS.DeployJournal
		if journal.Operation == state.OperationDelete && journal.Status == state.StatusRunning {
			if journal.Attempt > 0 {
				attempt = journal.Attempt
			}
			if journal.StartedAt != "" {
				startedAt = journal.StartedAt
			}
		} else if journal.Attempt > 0 {
			attempt = journal.Attempt + 1
		}
	}

	journal := failed.State.AWS.DeployJournal
	if journal == nil {
		journal = &state.AWSDeployJournal{
			Version:   1,
			Operation: state.OperationDelete,
			Attempt:   attempt,
			StartedAt: startedAt,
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
	if journalDeployment != nil {
		journal.Resources = mapEndpointJournalResourcesFromDeployment(journalDeployment, failedAt, state.ResourceStatusError, errMsg)
	}
	failed.State.AWS.DeployJournal = journal

	o.storeObservedEndpoint(failed)

	for i := range o.Project.Endpoints {
		if o.Project.Endpoints[i].ID == endpoint.ID {
			o.Project.Endpoints[i].OnDeploy = common.ActionDelete
			o.setDesiredEndpointAction(endpoint.ID, common.ActionDelete)
			break
		}
	}
}

// endpointNeedsBootstrapRoutingWire reports whether an HTTP endpoint should attach
// its listener rule on the current network edge before the linked service finishes bootstrap.
func endpointNeedsBootstrapRoutingWire(network *types.Network, endpoint types.Endpoint, bootstrappingServiceIDs map[string]struct{}) bool {
	if endpoint.OnDeploy == common.ActionDelete || endpoint.OnDeploy == common.ActionNoop {
		return false
	}
	if strings.TrimSpace(endpoint.Plan.Hostname) != "" {
		return false
	}
	if httprouting.EndpointHTTPRoutingCurrent(network, endpoint) {
		return false
	}
	if endpoint.OnDeploy == common.ActionUpdate && !httprouting.EndpointHTTPRoutingStale(network, endpoint) {
		return false
	}
	if !endpointNeedsDeploy(endpoint) && !httprouting.EndpointHTTPRoutingStale(network, endpoint) {
		return false
	}
	if endpoint.Plan.ServiceID == "" {
		return false
	}
	_, ok := bootstrappingServiceIDs[endpoint.Plan.ServiceID]
	return ok
}

func (o *Orchestrator) setEndpointDeployMode(deployer EndpointDeployer, mode EndpointDeployMode) {
	if cfg, ok := deployer.(ConfigurableEndpointDeployer); ok {
		cfg.SetDeployMode(mode)
	}
}

func (o *Orchestrator) deployEndpointBootstrapRouting(ctx context.Context, endpoint types.Endpoint) error {
	return o.deployEndpointWithMode(ctx, endpoint, EndpointDeployModeBootstrapRouting)
}

// deployEndpointPreServiceRouting rewires endpoint ALB routing before service bootstrap
// when the linked service may still be ERROR or DEPLOYING from a prior attempt.
func (o *Orchestrator) deployEndpointPreServiceRouting(ctx context.Context, endpoint types.Endpoint) error {
	mode := EndpointDeployModePreServiceRewire
	if httprouting.EndpointUsesHTTPEdgeRouting(endpoint) {
		mode = EndpointDeployModeBootstrapRouting
	}
	return o.deployEndpointWithMode(ctx, endpoint, mode)
}

func (o *Orchestrator) deployEndpointWithMode(ctx context.Context, endpoint types.Endpoint, mode EndpointDeployMode) error {
	endpoint = o.endpointFromObservedState(endpoint)
	service, err := o.serviceForEndpoint(endpoint)
	if err != nil {
		return fmt.Errorf("failed to wire endpoint routing for %s: %w", endpoint.DisplayName(), err)
	}

	provider, err := o.providerForEndpoint(service)
	if err != nil {
		return fmt.Errorf("failed to wire endpoint routing for %s: %w", endpoint.DisplayName(), err)
	}

	networkDeployment := o.networkDeploymentForService(service)
	deployer := provider.EndpointDeployer(endpoint, service)
	if deployer == nil {
		return fmt.Errorf("provider returned no endpoint deployer for %s", endpoint.ID)
	}
	o.setEndpointDeployMode(deployer, mode)
	networkWork := o.observedRuntimeNetwork()
	if binder, ok := deployer.(NetworkBindingEndpointDeployer); ok && networkWork != nil {
		binder.BindNetwork(networkWork)
	}

	deployment, err := deployer.Deploy(ctx, networkDeployment)
	o.applyEndpointNetwork(networkWork)
	if err != nil {
		o.updateEndpointStateFromPartialDeploy(endpoint, deployment)
		o.refreshNetworkView()
		return o.checkpointFailure(fmt.Errorf("failed to wire endpoint routing for %s: %w", endpoint.DisplayName(), err), fmt.Sprintf("failed to persist endpoint routing for %s", endpoint.DisplayName()))
	}

	o.updateEndpointStateFromPartialDeploy(endpoint, deployment)
	o.refreshNetworkView()
	if persistErr := o.persistStateOnFailure(); persistErr != nil {
		return fmt.Errorf("failed to persist endpoint routing for %s: %w", endpoint.DisplayName(), persistErr)
	}
	if deployment != nil && deployment.ListenerRuleARN != "" && endpoint.Plan.ServiceID != "" {
		o.deleteServiceBootstrapListenerRuleIfPresent(ctx, endpoint.Plan.ServiceID)
	}
	return nil
}

func (o *Orchestrator) deployOneEndpoint(ctx context.Context, planIndex int, endpoint types.Endpoint) error {
	endpointAction := o.endpointDeployAction(endpoint)
	o.renderer.OnEndpointDeployStart(endpoint.DisplayName(), endpoint.ID, endpointAction)
	o.markEndpointJournalRunning(endpoint, state.OperationCreate, types.StepAWSEndpointDeployStart)
	if err := o.persistStateOnFailure(); err != nil {
		return fmt.Errorf("failed to initialize deploy journal for endpoint %s: %w", endpoint.DisplayName(), err)
	}
	endpoint = o.endpointFromObservedState(endpoint)

	service, err := o.serviceForEndpoint(endpoint)
	if err != nil {
		o.updateEndpointStateAfterDeployFailure(endpoint, err, nil)
		return o.checkpointFailure(fmt.Errorf("failed to deploy endpoint %s: %w", endpoint.DisplayName(), err), fmt.Sprintf("failed to persist endpoint %s deploy failure", endpoint.DisplayName()))
	}

	provider, err := o.providerForEndpoint(service)
	if err != nil {
		o.updateEndpointStateAfterDeployFailure(endpoint, err, nil)
		return o.checkpointFailure(fmt.Errorf("failed to deploy endpoint %s: %w", endpoint.DisplayName(), err), fmt.Sprintf("failed to persist endpoint %s deploy failure", endpoint.DisplayName()))
	}

	networkDeployment := o.networkDeploymentForService(service)
	deployer := provider.EndpointDeployer(endpoint, service)
	if deployer == nil {
		return fmt.Errorf("provider returned no endpoint deployer for %s", endpoint.ID)
	}
	networkWork := o.observedRuntimeNetwork()
	if binder, ok := deployer.(NetworkBindingEndpointDeployer); ok && networkWork != nil {
		binder.BindNetwork(networkWork)
	}
	o.attachEndpointDeployObserver(ctx, endpoint, deployer, networkWork)

	deployment, err := deployer.Deploy(ctx, networkDeployment)
	o.applyEndpointNetwork(networkWork)
	if err != nil {
		o.updateEndpointStateFromPartialDeploy(endpoint, deployment)
		o.refreshNetworkView()
		o.updateEndpointStateAfterDeployFailure(endpoint, err, coalesceEndpointDeployment(endpointDeploymentSnapshot(deployer), deployment))
		return o.checkpointFailure(fmt.Errorf("failed to deploy endpoint %s: %w", endpoint.DisplayName(), err), fmt.Sprintf("failed to persist endpoint %s deploy failure", endpoint.DisplayName()))
	}

	o.refreshNetworkView()

	if deployment.Status == state.EndpointStatusWaiting {
		o.updateEndpointStateAfterWaiting(planIndex, endpoint, deployment)
		if persistErr := o.persistStateOnFailure(); persistErr != nil {
			return fmt.Errorf("failed to persist waiting endpoint state for %s: %w", endpoint.DisplayName(), persistErr)
		}
		o.renderer.OnEndpointWaiting(endpoint.DisplayName(), deployment)
		o.renderer.TrackPendingEndpoint(deployevent.PendingEndpointAction{
			Name:            endpoint.DisplayName(),
			WaitingOn:       deployment.WaitingOn,
			DNSInstructions: deployment.DNSInstructions,
		})
		return nil
	}

	o.updateEndpointStateAfterDeploy(planIndex, endpoint, deployment)
	if persistErr := o.persistStateOnFailure(); persistErr != nil {
		return fmt.Errorf("failed to persist endpoint state for %s: %w", endpoint.DisplayName(), persistErr)
	}

	if deployment != nil && deployment.ListenerRuleARN != "" && endpoint.Plan.ServiceID != "" {
		o.deleteServiceBootstrapListenerRuleIfPresent(ctx, endpoint.Plan.ServiceID)
	}

	o.renderer.OnEndpointDeploySuccess(endpoint.DisplayName(), o.endpointDeploySuccessInfo(endpoint, coalesceEndpointBaseURL(deployment.URL, endpoint)), endpointAction)
	return nil
}

func (o *Orchestrator) serviceForEndpoint(endpoint types.Endpoint) (types.Service, error) {
	serviceID := endpoint.Plan.ServiceID
	if serviceID == "" {
		return types.Service{}, fmt.Errorf("endpoint %s has no service_id", endpoint.DisplayName())
	}

	for _, srv := range o.Project.Services {
		if srv.ID == serviceID {
			return o.serviceFromStateOrPlan(srv), nil
		}
	}
	for _, srv := range o.StateProject.Services {
		if srv.ID == serviceID {
			return observedServiceRuntime(srv), nil
		}
	}
	return types.Service{}, fmt.Errorf("service %s referenced by endpoint %s was not found", serviceID, endpoint.DisplayName())
}

func (o *Orchestrator) attachEndpointDeployObserver(ctx context.Context, endpoint types.Endpoint, deployer EndpointDeployer, network *types.Network) {
	observable, ok := deployer.(StepObservableEndpointDeployer)
	if !ok {
		return
	}
	observable.SetDeployStepObserver(func(event deployevent.StepEvent) error {
		o.applyEndpointNetwork(network)
		o.renderer.OnEndpointStepEvent(event)
		if err := o.updateEndpointJournalFromStepEvent(endpoint.ID, state.OperationCreate, event); err != nil {
			return err
		}
		return o.persistStateOnFailure()
	})
}

func (o *Orchestrator) markEndpointJournalRunning(endpoint types.Endpoint, operation state.Operation, stepKey string) {
	o.journal.MarkEndpointRunning(endpoint, operation, stepKey)
	o.refreshEndpointView(endpoint.ID)
}

func (o *Orchestrator) refreshEndpointView(endpointID string) {
	if o.Project == nil || o.StateProject == nil {
		return
	}
	for i := range o.Project.Endpoints {
		if o.Project.Endpoints[i].ID != endpointID {
			continue
		}
		for j := range o.StateProject.Endpoints {
			if o.StateProject.Endpoints[j].ID == endpointID {
				o.Project.Endpoints[i].State = cloneEndpointState(o.StateProject.Endpoints[j])
				return
			}
		}
		return
	}
}

func (o *Orchestrator) storeObservedEndpoint(endpoint types.Endpoint) {
	for i := range o.StateProject.Endpoints {
		if o.StateProject.Endpoints[i].ID == endpoint.ID {
			o.StateProject.Endpoints[i] = cloneEndpointState(endpoint.State)
			o.refreshEndpointView(endpoint.ID)
			return
		}
	}
	o.StateProject.Endpoints = append(o.StateProject.Endpoints, cloneEndpointState(endpoint.State))
	o.refreshEndpointView(endpoint.ID)
}

// endpointFromObservedState keeps desired routing configuration while supplying
// current deployed resources and journal to the provider.
func (o *Orchestrator) endpointFromObservedState(endpoint types.Endpoint) types.Endpoint {
	if o.StateProject != nil {
		for i := range o.StateProject.Endpoints {
			if o.StateProject.Endpoints[i].ID == endpoint.ID {
				endpoint.State = o.StateProject.Endpoints[i]
				break
			}
		}
	}
	endpoint.Meta.UpdatedAt = copyValue(endpoint.Meta.UpdatedAt)
	endpoint.State = cloneEndpointState(endpoint.State)
	return endpoint
}

func (o *Orchestrator) updateEndpointJournalFromStepEvent(endpointID string, operation state.Operation, event deployevent.StepEvent) error {
	if err := o.journal.RecordEndpointStepEvent(endpointID, operation, event); err != nil {
		return err
	}
	o.refreshEndpointView(endpointID)
	return nil
}

func (o *Orchestrator) updateEndpointStateAfterWaiting(planIndex int, endpoint types.Endpoint, deployment *EndpointDeployment) {
	updated := o.Project.Endpoints[planIndex]
	// Keep on_deploy until ACTIVE - external DNS action is still required.

	waitStep := currentWaitingStep(deployment)
	var prior *state.AWSDeployJournal
	var cutoverPreviousServices []string
	for i := range o.StateProject.Endpoints {
		if o.StateProject.Endpoints[i].ID != updated.ID {
			continue
		}
		if aws := o.StateProject.Endpoints[i].AWS; aws != nil {
			prior = aws.DeployJournal
			cutoverPreviousServices = append([]string(nil), aws.CutoverPreviousServices...)
		}
		break
	}
	attempt, startedAt := journalAttemptStartedAt(prior, deployment.CreatedAt)
	journal := &state.AWSDeployJournal{
		Version:     1,
		Operation:   state.OperationCreate,
		Attempt:     attempt,
		Status:      state.StatusRunning,
		CurrentStep: waitStep,
		StartedAt:   startedAt,
		UpdatedAt:   deployment.UpdatedAt,
		Steps:       map[string]state.Step{},
		Resources:   mapEndpointJournalResourcesFromDeployment(deployment, waitStep, state.ResourceStatusPresent, ""),
	}
	mergePriorDeployJournal(journal, prior, priorJournalMergeStepsAndResources)

	updated.State.Status = state.EndpointStatusWaiting
	updated.State.WaitingOn = deployment.WaitingOn
	updated.State.ID = updated.ID
	updated.State.AWS = &state.EndpointAWS{
		URL:                     deployment.URL,
		Hostname:                deployment.Hostname,
		TargetHostname:          deployment.TargetHostname,
		PathPrefix:              deployment.PathPrefix,
		TargetGroupARN:          deployment.TargetGroupARN,
		CertificateARN:          deployment.CertificateARN,
		ListenerARN:             deployment.ListenerARN,
		ListenerRuleARN:         deployment.ListenerRuleARN,
		CutoverPreviousServices: cutoverPreviousServices,
		DeployJournal:           journal,
	}

	if planIndex >= 0 && planIndex < len(o.Project.Endpoints) {
		o.Project.Endpoints[planIndex] = updated
		o.setDesiredEndpointAction(updated.ID, updated.OnDeploy)
	}

	o.storeObservedEndpoint(updated)
}

func currentWaitingStep(deployment *EndpointDeployment) string {
	if deployment == nil {
		return types.StepAWSEndpointCertificateWaitValidation
	}
	switch deployment.WaitingOn {
	case state.EndpointWaitingOnEndpointDNS:
		return types.StepAWSEndpointDNSVerify
	default:
		return types.StepAWSEndpointCertificateWaitValidation
	}
}

func (o *Orchestrator) updateEndpointStateAfterDeploy(planIndex int, endpoint types.Endpoint, deployment *EndpointDeployment) {
	updated := o.Project.Endpoints[planIndex]
	updated.OnDeploy = ""

	var prior *state.AWSDeployJournal
	var cutoverPreviousServices []string
	for i := range o.StateProject.Endpoints {
		if o.StateProject.Endpoints[i].ID != updated.ID {
			continue
		}
		if aws := o.StateProject.Endpoints[i].AWS; aws != nil {
			prior = aws.DeployJournal
			cutoverPreviousServices = append([]string(nil), aws.CutoverPreviousServices...)
		}
		break
	}

	journal := successJournalFromPrior(
		prior,
		deployment.CreatedAt,
		state.OperationCreate,
		types.StepAWSEndpointDeployComplete,
		deployment.UpdatedAt,
		mapEndpointJournalResourcesFromDeployment(deployment, types.StepAWSEndpointDeployComplete, state.ResourceStatusPresent, ""),
		string(state.EndpointStatusActive),
		priorJournalMergeStepsAndResources,
	)

	updated.State.Status = state.EndpointStatusActive
	updated.State.WaitingOn = ""
	updated.State.ID = updated.ID
	updated.State.AWS = &state.EndpointAWS{
		URL:                     deployment.URL,
		Hostname:                deployment.Hostname,
		TargetHostname:          deployment.TargetHostname,
		PathPrefix:              deployment.PathPrefix,
		TargetGroupARN:          deployment.TargetGroupARN,
		CertificateARN:          deployment.CertificateARN,
		ListenerARN:             deployment.ListenerARN,
		ListenerRuleARN:         deployment.ListenerRuleARN,
		CutoverPreviousServices: cutoverPreviousServices,
		DeployJournal:           journal,
	}

	if planIndex >= 0 && planIndex < len(o.Project.Endpoints) {
		o.Project.Endpoints[planIndex] = updated
		o.setDesiredEndpointAction(updated.ID, updated.OnDeploy)
	}

	o.storeObservedEndpoint(updated)
}

func (o *Orchestrator) updateEndpointStateFromPartialDeploy(endpoint types.Endpoint, deployment *EndpointDeployment) {
	if deployment == nil {
		return
	}

	stateIndex := -1
	for i := range o.StateProject.Endpoints {
		if o.StateProject.Endpoints[i].ID == endpoint.ID {
			stateIndex = i
			break
		}
	}

	partial := endpoint
	if stateIndex >= 0 {
		partial = observedEndpointRuntime(o.StateProject.Endpoints[stateIndex])
	}
	if partial.State.AWS == nil {
		partial.State.AWS = &state.EndpointAWS{}
	}
	if deployment.ListenerRuleARN != "" {
		partial.State.AWS.ListenerRuleARN = deployment.ListenerRuleARN
	}
	if deployment.ListenerARN != "" {
		partial.State.AWS.ListenerARN = deployment.ListenerARN
	}
	if deployment.TargetGroupARN != "" {
		partial.State.AWS.TargetGroupARN = deployment.TargetGroupARN
	}
	if deployment.CertificateARN != "" {
		partial.State.AWS.CertificateARN = deployment.CertificateARN
	}
	if deployment.Hostname != "" {
		partial.State.AWS.Hostname = deployment.Hostname
	}
	if deployment.URL != "" {
		partial.State.AWS.URL = deployment.URL
	}
	if deployment.PathPrefix != "" {
		partial.State.AWS.PathPrefix = deployment.PathPrefix
	}
	if deployment.TargetHostname != "" {
		partial.State.AWS.TargetHostname = deployment.TargetHostname
	}
	partial.State.ID = endpoint.ID

	o.storeObservedEndpoint(partial)
}

func (o *Orchestrator) updateEndpointStateAfterDeployFailure(endpoint types.Endpoint, cause error, journalDeployment *EndpointDeployment) {
	now := time.Now().UTC().Format(time.RFC3339)
	errMsg := "deploy failed"
	failedAt := types.StepAWSEndpointDeployStart
	if cause != nil {
		errMsg = cause.Error()
		var stepErr *StepError
		if errors.As(cause, &stepErr) && stepErr != nil && stepErr.StepKey != "" {
			failedAt = stepErr.StepKey
		}
	}

	stateIndex := -1
	for i := range o.StateProject.Endpoints {
		if o.StateProject.Endpoints[i].ID == endpoint.ID {
			stateIndex = i
			break
		}
	}

	failed := endpoint
	if stateIndex >= 0 {
		failed = observedEndpointRuntime(o.StateProject.Endpoints[stateIndex])
	}

	attempt := 1
	startedAt := now
	if failed.State.AWS != nil && failed.State.AWS.DeployJournal != nil {
		journal := failed.State.AWS.DeployJournal
		if journal.Operation == state.OperationCreate && journal.Status == state.StatusRunning {
			if journal.Attempt > 0 {
				attempt = journal.Attempt
			}
			if journal.StartedAt != "" {
				startedAt = journal.StartedAt
			}
		} else if journal.Attempt > 0 {
			attempt = journal.Attempt + 1
		}
	}

	failed.State.Status = state.EndpointStatusError
	failed.State.WaitingOn = ""
	failed.State.ID = endpoint.ID
	if failed.State.AWS == nil {
		failed.State.AWS = &state.EndpointAWS{}
	}

	journal := failed.State.AWS.DeployJournal
	if journal == nil {
		journal = &state.AWSDeployJournal{
			Version:   1,
			Operation: state.OperationCreate,
			Attempt:   attempt,
			StartedAt: startedAt,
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
	if journalDeployment != nil {
		journal.Resources = mapEndpointJournalResourcesFromDeployment(journalDeployment, failedAt, state.ResourceStatusPresent, "")
	}
	failed.State.AWS.DeployJournal = journal

	o.storeObservedEndpoint(failed)
}

func mapEndpointJournalResourcesFromDeployment(dep *EndpointDeployment, lastStep string, status state.ResourceStatus, errMsg string) map[string]state.AWSDeployResource {
	return deployevent.MapEndpointJournalResourcesFromDeployment(dep, lastStep, status, errMsg)
}

func observedEndpointRuntime(observed state.Endpoint) types.Endpoint {
	return types.Endpoint{ID: observed.ID, State: cloneEndpointState(observed)}
}

func (o *Orchestrator) applyEndpointNetwork(network *types.Network) {
	if network != nil {
		o.StateProject.Network = cloneInputNetwork(repository.ObservedNetworkState(network.State))
	}
}
