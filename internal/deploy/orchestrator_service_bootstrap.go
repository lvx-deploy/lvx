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
	"errors"
	"fmt"
	"lvx-deploy/internal/defaults"
	"lvx-deploy/internal/deploy/deployment"
	"lvx-deploy/internal/servicebind"
	"lvx-deploy/internal/servicescaling"
	"lvx-deploy/internal/staging/cloudwatch"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/state"
	"os"
	"strings"
	"sync"
	"time"

	"golang.org/x/sync/errgroup"
)

// Bootstrap watch timing. Tests may override.
var (
	serviceBootstrapPollInterval = 15 * time.Second
	serviceBootstrapWatchTimeout = deployment.ServiceBootstrapTimeout
)

// StdinIsTerminal reports whether stdin is interactive. Tests may override.
var StdinIsTerminal = func() bool {
	return true
}

func (o *Orchestrator) serviceNeedsProvision(service types.Service) bool {
	if service.OnDeploy == common.ActionNoop || service.OnDeploy == common.ActionDelete {
		return false
	}
	if service.State.Status == state.ServiceStatusDeploying {
		return false
	}
	return o.serviceNeedsDeploy(service)
}

func (o *Orchestrator) serviceNeedsBootstrap(service types.Service) bool {
	return service.State.Status == state.ServiceStatusDeploying
}

func (o *Orchestrator) collectBootstrappingServices() []types.Service {
	var out []types.Service
	for i := range o.Project.Services {
		srv := o.serviceFromStateOrPlan(o.Project.Services[i])
		if o.serviceNeedsBootstrap(srv) {
			out = append(out, srv)
		}
	}
	return out
}

func (o *Orchestrator) shouldWaitForBootstrap(count int) bool {
	if count <= 0 {
		return false
	}
	switch o.ServiceWaitPolicy {
	case ServiceWaitAlways:
		return true
	case ServiceWaitNever:
		return false
	default:
		// Auto: wait for any count when interactive (Enter detaches); detach in non-TTY.
		return StdinIsTerminal()
	}
}

// Max concurrent service provision goroutines. Tests may override.
var serviceProvisionMaxParallel = 5

type serviceProvisionJob struct {
	planIndex int
	service   types.Service
}

// labelServiceProvisionSubsteps reports whether journal sub-steps should include the
// service name prefix (parallel provision interleaves step lines from multiple services).
func (o *Orchestrator) labelServiceProvisionSubsteps() bool {
	return len(o.collectProvisionJobs()) > 1
}

func (o *Orchestrator) collectProvisionJobs() []serviceProvisionJob {
	var jobs []serviceProvisionJob
	for i := range o.Project.Services {
		service := o.Project.Services[i]
		if service.OnDeploy == common.ActionNoop || service.OnDeploy == common.ActionDelete {
			continue
		}
		if !o.serviceNeedsProvision(service) {
			continue
		}
		if ready, msg := o.serviceAssetsReady(service); !ready {
			o.renderer.OnServiceWaiting(service.DisplayName(), msg)
			continue
		}
		jobs = append(jobs, serviceProvisionJob{planIndex: i, service: service})
	}
	return jobs
}

func (o *Orchestrator) provisionServices(ctx context.Context) error {
	jobs := o.collectProvisionJobs()
	if len(jobs) == 0 {
		return nil
	}
	labelSteps := o.labelServiceProvisionSubsteps()
	if len(jobs) == 1 {
		return o.provisionService(ctx, jobs[0].planIndex, jobs[0].service, nil, labelSteps)
	}

	o.renderer.OnServicesProvisionParallel(len(jobs))

	g, gctx := errgroup.WithContext(ctx)
	g.SetLimit(serviceProvisionMaxParallel)
	var mu sync.Mutex

	for _, job := range jobs {
		job := job
		g.Go(func() error {
			return o.provisionService(gctx, job.planIndex, job.service, &mu, labelSteps)
		})
	}
	return g.Wait()
}

func (o *Orchestrator) setServiceDeployMode(deployer ServiceDeployer, mode ServiceDeployMode) {
	if cfg, ok := deployer.(ConfigurableServiceDeployer); ok {
		cfg.SetDeployMode(mode)
	}
}

func (o *Orchestrator) setServiceDeleteMode(deployer ServiceDeployer, mode ServiceDeleteMode) {
	if cfg, ok := deployer.(ConfigurableServiceDeployer); ok {
		cfg.SetDeleteMode(mode)
	}
}

func (o *Orchestrator) attachServiceDeployObserver(ctx context.Context, service types.Service, deployer ServiceDeployer, mu *sync.Mutex, labelSteps bool) {
	if observable, ok := deployer.(StepObservableServiceDeployer); ok {
		label := ""
		if labelSteps {
			label = service.DisplayName()
		}
		observable.SetDeployStepObserver(func(event deployment.StepEvent) error {
			if mu != nil {
				mu.Lock()
				defer mu.Unlock()
			}
			o.renderer.OnServiceStepEventLabeled(label, event)
			if err := o.updateServiceJournalFromStepEvent(service.ID, state.OperationCreate, event); err != nil {
				return err
			}
			return o.persistStateOnFailure()
		})
	}
}

func (o *Orchestrator) withProvisionLock(mu *sync.Mutex, fn func() error) error {
	if mu != nil {
		mu.Lock()
		defer mu.Unlock()
	}
	return fn()
}

func (o *Orchestrator) provisionService(ctx context.Context, planIndex int, service types.Service, mu *sync.Mutex, labelSteps bool) error {
	if err := o.withProvisionLock(mu, func() error {
		o.renderer.OnServiceDeployStart(service.DisplayName(), service.ID, service.OnDeploy)
		o.markServiceJournalRunning(service, state.OperationCreate, types.StepAWSServiceDeployStart)
		return o.persistStateOnFailure()
	}); err != nil {
		return fmt.Errorf("failed to initialize deploy journal for service %s: %w", service.DisplayName(), err)
	}

	var (
		boundService      types.Service
		cloudProvider     ServiceProvider
		networkDeployment *NetworkDeployment
		deployer          ServiceDeployer
	)
	if err := o.withProvisionLock(mu, func() error {
		boundService = o.serviceFromStateOrPlan(service)
		var bindErr error
		boundService, bindErr = servicebind.BindServiceAssets(boundService, o.Project.Assets)
		if bindErr != nil {
			return fmt.Errorf("failed to bind assets for service %s: %w", service.DisplayName(), bindErr)
		}
		var providerErr error
		cloudProvider, providerErr = o.providerForService(boundService)
		if providerErr != nil {
			o.updateServiceStateAfterDeployFailure(boundService, providerErr, nil)
			return o.checkpointFailure(fmt.Errorf("failed to deploy service %s: %w", service.DisplayName(), providerErr), fmt.Sprintf("failed to persist service %s deploy failure", service.DisplayName()))
		}
		networkDeployment = o.networkDeploymentForService(boundService)
		deployer = cloudProvider.ServiceDeployer(serviceProviderSnapshot(boundService))
		if deployer == nil {
			return fmt.Errorf("provider returned no service deployer for %s", boundService.ID)
		}
		o.setServiceDeployMode(deployer, ServiceDeployModeProvisionOnly)
		o.attachServiceDeployObserver(ctx, boundService, deployer, mu, labelSteps)
		return nil
	}); err != nil {
		return err
	}

	// AWS API work runs without the lock; journal/renderer callbacks re-acquire it.
	deployment, err := deployer.Deploy(ctx, networkDeployment)
	if err != nil {
		_ = o.withProvisionLock(mu, func() error {
			o.updateServiceStateFromPartialDeploy(boundService, deployment)
			o.updateServiceStateAfterDeployFailure(boundService, err, coalesceServiceDeployment(serviceDeploymentSnapshot(deployer), deployment))
			err = o.checkpointFailure(fmt.Errorf("failed to deploy service %s: %w", boundService.DisplayName(), err), fmt.Sprintf("failed to persist service %s deploy failure", boundService.DisplayName()))
			return err
		})
		return err
	}

	return o.withProvisionLock(mu, func() error {
		if deployment != nil && !deployment.ProvisionRequiresBootstrap {
			o.updateServiceStateAfterDeploy(planIndex, boundService, deployment)
		} else {
			o.updateServiceStateAfterProvision(planIndex, boundService, deployment)
		}
		if persistErr := o.persistStateOnFailure(); persistErr != nil {
			return fmt.Errorf("failed to persist provision state for service %s: %w", boundService.DisplayName(), persistErr)
		}
		if deployment != nil && !deployment.ProvisionRequiresBootstrap {
			o.renderer.OnServiceDeploySuccess(boundService.DisplayName(), serviceDeploySuccessInfo(o.serviceFromStateOrPlan(boundService)), boundService.OnDeploy)
		} else {
			scalingChange := servicescaling.ClassifyActiveUpdate(
				boundService.State.Status,
				boundService.State.ReconciledScaling,
				boundService.Plan.Scaling,
			)
			o.renderer.OnServiceProvisioned(boundService.DisplayName(), boundService.OnDeploy, scalingChange)
		}
		return nil
	})
}

func (o *Orchestrator) finalizeServiceBootstrap(ctx context.Context, services []types.Service) error {
	labelSteps := len(services) > 1
	for _, service := range services {
		srv := o.serviceFromStateOrPlan(service)
		if !o.serviceNeedsBootstrap(srv) {
			continue
		}

		planIndex := o.servicePlanIndex(srv.ID)
		if err := o.finalizeOneServiceBootstrap(ctx, planIndex, srv, labelSteps); err != nil {
			return err
		}
	}
	return nil
}

func (o *Orchestrator) finalizeOneServiceBootstrap(ctx context.Context, planIndex int, service types.Service, labelSteps bool) error {
	service, bindErr := servicebind.BindServiceAssets(service, o.Project.Assets)
	if bindErr != nil {
		return fmt.Errorf("failed to bind assets for service %s: %w", service.DisplayName(), bindErr)
	}

	cloudProvider, providerErr := o.providerForService(service)
	if providerErr != nil {
		o.updateServiceStateAfterDeployFailure(service, providerErr, nil)
		return o.checkpointFailure(fmt.Errorf("failed to finalize service %s: %w", service.DisplayName(), providerErr), fmt.Sprintf("failed to record startup failure for service %s", service.DisplayName()))
	}

	networkDeployment := o.networkDeploymentForService(service)
	deployer := cloudProvider.ServiceDeployer(serviceProviderSnapshot(service))
	if deployer == nil {
		return fmt.Errorf("provider returned no service deployer for %s", service.ID)
	}
	o.setServiceDeployMode(deployer, ServiceDeployModeBootstrapOnly)
	o.attachServiceDeployObserver(ctx, service, deployer, nil, labelSteps)

	deployment, err := deployer.Deploy(ctx, networkDeployment)
	if err != nil {
		o.updateServiceStateFromPartialDeploy(service, deployment)
		o.updateServiceStateAfterDeployFailure(service, err, coalesceServiceDeployment(serviceDeploymentSnapshot(deployer), deployment))
		return o.checkpointFailure(fmt.Errorf("failed to finalize service %s: %w", service.DisplayName(), err), fmt.Sprintf("failed to record startup failure for service %s", service.DisplayName()))
	}

	o.updateServiceStateAfterDeploy(planIndex, service, deployment)
	if persistErr := o.persistStateOnFailure(); persistErr != nil {
		return fmt.Errorf("failed to persist finalized state for service %s: %w", service.DisplayName(), persistErr)
	}
	o.renderer.OnServiceDeploySuccess(service.DisplayName(), serviceDeploySuccessInfo(o.serviceFromStateOrPlan(service)), service.OnDeploy)
	return nil
}

func (o *Orchestrator) servicePlanIndex(serviceID string) int {
	for i := range o.Project.Services {
		if o.Project.Services[i].ID == serviceID {
			return i
		}
	}
	return -1
}

func (o *Orchestrator) serviceTargetGroupARN(service types.Service) string {
	if service.State.DeployJournal == nil || service.State.DeployJournal.Resources == nil {
		return ""
	}
	if r, ok := service.State.DeployJournal.Resources[types.ResourceKeyServiceTG]; ok {
		return r.ARN
	}
	return ""
}

func (o *Orchestrator) serviceBootstrapRegion(service types.Service) string {
	if td := o.networkDeploymentForService(service); td != nil && td.Region != "" {
		return td.Region
	}
	return ""
}

func serviceBootstrapReadiness(service types.Service, snapshot ServiceTargetHealthSnapshot) (required int, ready bool) {
	requiredCapacity, exact := servicescaling.BootstrapRequirement(service.Plan.Scaling, service.State.ReconciledScaling)
	return int(requiredCapacity), servicescaling.BootstrapPopulationReady(snapshot.Healthy, snapshot.Total, requiredCapacity, exact)
}

func (o *Orchestrator) pollServiceBootstrapStatuses(ctx context.Context, services []types.Service) ([]deployment.ServiceBootstrapStatus, bool, error) {
	statuses := make([]deployment.ServiceBootstrapStatus, 0, len(services))
	allReady := true

	for _, service := range services {
		srv := o.serviceFromStateOrPlan(service)
		st := deployment.ServiceBootstrapStatus{
			ServiceID:   srv.ID,
			ServiceName: srv.DisplayName(),
			Summary:     "no instances registered yet",
		}

		tgARN := o.serviceTargetGroupARN(srv)
		if tgARN == "" {
			allReady = false
			statuses = append(statuses, st)
			continue
		}

		provider, err := o.providerForService(srv)
		if err != nil {
			return nil, false, err
		}
		checker, ok := provider.(ServiceBootstrapHealthChecker)
		if !ok {
			return nil, false, fmt.Errorf("provider for service %s does not support startup health checks", srv.DisplayName())
		}

		snapshot, err := checker.CheckServiceBootstrapHealth(ctx, o.serviceBootstrapRegion(srv), tgARN)
		if err != nil {
			return nil, false, fmt.Errorf("failed to check instance health for service %s: %w", srv.DisplayName(), err)
		}

		st.Healthy = snapshot.Healthy
		st.Total = snapshot.Total
		st.Summary = snapshot.Summary
		st.RawSummary = snapshot.RawSummary
		st.InstanceIDs = snapshot.InstanceIDs
		st.UnusedCount = snapshot.UnusedCount
		st.UnhealthyFailedChecks = snapshot.UnhealthyFailedChecks
		st.Required, st.Ready = serviceBootstrapReadiness(srv, snapshot)
		if !st.Ready {
			allReady = false
		}
		statuses = append(statuses, st)
	}

	return statuses, allReady, nil
}

// watchServiceBootstrap polls target health until all services are healthy, the
// watch times out, early-fail conditions trip, or the user presses enter. Poll
// failures, early-fail, and timeout mark bootstrapping services ERROR (Enter
// detach leaves them DEPLOYING).
// Returns skipped=true when the user detached without waiting for finalize.
func (o *Orchestrator) watchServiceBootstrap(ctx context.Context, services []types.Service) (skipped bool, err error) {
	deadline := time.Now().Add(serviceBootstrapWatchTimeout)
	tracker := newBootstrapWatchTracker(nil)

	statuses, allReady, err := o.pollServiceBootstrapStatuses(ctx, services)
	if err != nil {
		return false, o.failBootstrapWatch(services, err)
	}
	if allReady {
		return false, nil
	}
	if earlyErr := tracker.observe(statuses); earlyErr != nil {
		earlyErr = appendBootstrapCloudWatchHints(earlyErr, o.serviceCloudWatchLogHints(services))
		o.renderer.OnBootstrapFailed(earlyErr.Error())
		return false, o.failBootstrapWatch(services, earlyErr)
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

	ticker := time.NewTicker(serviceBootstrapPollInterval)
	defer ticker.Stop()

	o.renderer.StartServiceBootstrapWatch()
	o.renderer.UpdateServiceBootstrapWatch(statuses)

	for {
		select {
		case <-ctx.Done():
			if userCanceledDeployContext(ctx) {
				o.renderer.EndBootstrapWatchAfterUserDetach()
				o.noteWatchUserDetach(ctx)
				return true, nil
			}
			o.renderer.EndServiceBootstrapWatchFailed()
			return false, o.failBootstrapWatch(services, fmt.Errorf("service startup watch canceled: %w", ctx.Err()))

		case <-enterCh:
			o.renderer.EndBootstrapWatchAfterUserDetach()
			o.noteWatchUserDetach(ctx)
			return true, nil

		case <-ticker.C:
			if time.Now().After(deadline) {
				timeoutErr := fmt.Errorf(
					"timed out after %s waiting for service startup: %s",
					serviceBootstrapWatchTimeout,
					formatBootstrapStatusSummary(statuses),
				)
				timeoutErr = appendBootstrapCloudWatchHints(timeoutErr, o.serviceCloudWatchLogHints(services))
				o.renderer.EndServiceBootstrapWatchFailed()
				o.renderer.OnBootstrapFailed(timeoutErr.Error())
				return false, o.failBootstrapWatch(services, timeoutErr)
			}

			statuses, allReady, err = o.pollServiceBootstrapStatuses(ctx, services)
			if err != nil {
				o.renderer.EndServiceBootstrapWatchFailed()
				o.renderer.OnBootstrapFailed(err.Error())
				return false, o.failBootstrapWatch(services, err)
			}

			o.renderer.UpdateServiceBootstrapWatch(statuses)

			if allReady {
				o.renderer.EndServiceBootstrapWatch()
				return false, nil
			}

			if earlyErr := tracker.observe(statuses); earlyErr != nil {
				earlyErr = appendBootstrapCloudWatchHints(earlyErr, o.serviceCloudWatchLogHints(services))
				o.renderer.EndServiceBootstrapWatchFailed()
				o.renderer.OnBootstrapFailed(earlyErr.Error())
				return false, o.failBootstrapWatch(services, earlyErr)
			}
		}
	}
}

// markBootstrappingServicesFailed sets ERROR + failed journal on services still DEPLOYING.
func (o *Orchestrator) markBootstrappingServicesFailed(services []types.Service, cause error) {
	stepCause := cause
	var stepErr *StepError
	if !errors.As(cause, &stepErr) {
		stepCause = &StepError{StepKey: types.StepAWSServiceWaitReady, Err: cause}
	}

	for _, service := range services {
		srv := o.serviceFromStateOrPlan(service)
		if srv.State.Status != state.ServiceStatusDeploying {
			continue
		}
		// Observed state includes resources added after provision, such as
		// bootstrap routing, which an earlier provider result cannot reflect.
		o.updateServiceStateAfterDeployFailure(srv, stepCause, nil)
	}
}

// failBootstrapWatch marks DEPLOYING services ERROR, persists state, and returns cause.
func (o *Orchestrator) failBootstrapWatch(services []types.Service, cause error) error {
	o.markBootstrappingServicesFailed(services, cause)
	if persistErr := o.persistStateOnFailure(); persistErr != nil {
		return fmt.Errorf("%w (also failed to persist state: %v)", cause, persistErr)
	}
	return cause
}

func formatBootstrapStatusSummary(statuses []deployment.ServiceBootstrapStatus) string {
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
		required := st.Required
		if required <= 0 {
			required = st.Total
		}
		population := fmt.Sprintf("%d/%d instances healthy", st.Healthy, required)
		if st.Total != required {
			population += fmt.Sprintf(", %d registered", st.Total)
		}
		parts = append(parts, fmt.Sprintf("%s %s (%s)", name, population, summary))
	}
	return strings.Join(parts, "; ")
}

func (o *Orchestrator) serviceCloudWatchLogHints(services []types.Service) string {
	region := ""
	if o.Project != nil {
		region = strings.TrimSpace(o.Project.Provider.AWS.Region)
	}
	projectID := ""
	if o.Project != nil {
		projectID = strings.TrimSpace(o.Project.ID)
	}
	if region == "" || projectID == "" {
		return ""
	}
	var lines []string
	for _, srv := range services {
		group := defaults.CloudWatchServiceLogGroup(projectID, srv.ID)
		link := cloudwatch.LogGroupDeepLink(region, group)
		if link == "" {
			continue
		}
		name := srv.DisplayName()
		if name == "" {
			name = srv.ID
		}
		lines = append(lines, fmt.Sprintf("CloudWatch logs (%s): %s", name, link))
	}
	if len(lines) == 0 {
		return ""
	}
	return strings.Join(lines, "\n")
}

func appendBootstrapCloudWatchHints(err error, hints string) error {
	if err == nil || strings.TrimSpace(hints) == "" {
		return err
	}
	return fmt.Errorf("%w\n%s", err, hints)
}

func (o *Orchestrator) updateServiceStateAfterProvision(planIndex int, service types.Service, deployment *ServiceDeployment) {
	updatedService := o.Project.Services[planIndex]
	updatedService = o.serviceFromStateOrPlan(updatedService)
	updatedService.State.Status = state.ServiceStatusDeploying

	now := deployment.UpdatedAt
	attempt := 1
	startedAt := now
	if updatedService.State.DeployJournal != nil {
		journal := updatedService.State.DeployJournal
		if journal.Attempt > 0 {
			attempt = journal.Attempt
		}
		if journal.StartedAt != "" {
			startedAt = journal.StartedAt
		}
	}

	waitStep := types.StepAWSServiceWaitInstance
	journal := &state.AWSDeployJournal{
		Version:     1,
		Operation:   state.OperationCreate,
		Attempt:     attempt,
		Status:      state.StatusRunning,
		CurrentStep: waitStep,
		StartedAt:   startedAt,
		UpdatedAt:   now,
		StepOrder:   []string{waitStep},
		Steps: map[string]state.Step{
			waitStep: {
				Status:    state.StatusRunning,
				StartedAt: now,
				UpdatedAt: now,
			},
		},
		Resources: mapServiceJournalResourcesFromDeployment(deployment, waitStep, state.ResourceStatusPresent, ""),
	}
	updatedService.State.DeployJournal = journal

	if planIndex >= 0 && planIndex < len(o.Project.Services) {
		o.Project.Services[planIndex] = updatedService
		o.setDesiredServiceAction(updatedService.ID, updatedService.OnDeploy)
	}

	o.storeObservedService(updatedService)
}

func (o *Orchestrator) runServiceBootstrapPhase(ctx context.Context) error {
	bootstrapping := o.collectBootstrappingServices()
	if len(bootstrapping) == 0 {
		return nil
	}

	if !o.shouldWaitForBootstrap(len(bootstrapping)) {
		o.renderer.OnBootstrapDetached(len(bootstrapping))
		return nil
	}

	skipped, err := o.watchServiceBootstrap(ctx, bootstrapping)
	if err != nil {
		return err
	}
	if skipped {
		return nil
	}

	if err := o.finalizeServiceBootstrap(ctx, bootstrapping); err != nil {
		return err
	}
	if len(bootstrapping) > 1 {
		o.renderer.OnBootstrapComplete()
	}
	return nil
}
