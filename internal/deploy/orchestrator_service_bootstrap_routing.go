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
	"lvx-deploy/internal/deploy/deployment"

	"lvx-deploy/internal/clioutput"
	"lvx-deploy/internal/servicebind"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/state"
)

// wireBootstrapRoutingBeforeServiceBootstrap attaches ALB listener rules needed for
// ELB target health before bootstrap watch. Order:
//  1. Pending HTTP endpoint rules (user-facing routes)
//  2. Ephemeral service bootstrap rules for services still without HTTP routing
func (o *Orchestrator) wireBootstrapRoutingBeforeServiceBootstrap(ctx context.Context) error {
	bootstrapping := o.collectBootstrappingServices()
	if len(bootstrapping) == 0 {
		return nil
	}

	bootstrappingIDs := make(map[string]struct{}, len(bootstrapping))
	for _, srv := range bootstrapping {
		bootstrappingIDs[srv.ID] = struct{}{}
	}

	network := o.observedRuntimeNetwork()
	for _, endpoint := range o.Project.Endpoints {
		if !endpointNeedsBootstrapRoutingWire(network, endpoint, bootstrappingIDs) {
			continue
		}
		if err := o.deployEndpointBootstrapRouting(ctx, endpoint); err != nil {
			return err
		}
	}

	// Re-read bootstrapping services after endpoint wiring may have updated state.
	if o.Project == nil {
		return nil
	}
	for i := range o.Project.Services {
		srv := o.serviceFromStateOrPlan(o.Project.Services[i])
		if !ServiceNeedsBootstrapListenerRule(network, *o.Project, srv, bootstrappingIDs) {
			continue
		}
		if err := o.deployServiceBootstrapRouting(ctx, srv); err != nil {
			return err
		}
	}
	return nil
}

// wireEndpointRoutingBeforeServiceBootstrap is kept as an alias for call sites /
// older references; prefer wireBootstrapRoutingBeforeServiceBootstrap.
func (o *Orchestrator) wireEndpointRoutingBeforeServiceBootstrap(ctx context.Context) error {
	return o.wireBootstrapRoutingBeforeServiceBootstrap(ctx)
}

func (o *Orchestrator) deployServiceBootstrapRouting(ctx context.Context, service types.Service) error {
	service, bindErr := servicebind.BindServiceAssets(service, o.Project.Assets)
	if bindErr != nil {
		return fmt.Errorf("failed to configure health check routing for service %s: %w", service.DisplayName(), bindErr)
	}

	provider, err := o.providerForService(service)
	if err != nil {
		return fmt.Errorf("failed to configure health check routing for service %s: %w", service.DisplayName(), err)
	}

	networkDeployment := o.networkDeploymentForService(service)
	deployer := provider.ServiceDeployer(serviceProviderSnapshot(service))
	if deployer == nil {
		return fmt.Errorf("provider returned no service deployer for %s", service.ID)
	}
	o.setServiceDeployMode(deployer, ServiceDeployModeBootstrapRoutingOnly)
	o.attachServiceDeployObserver(ctx, service, deployer, nil, false)

	deployment, err := deployer.Deploy(ctx, networkDeployment)
	if err != nil {
		o.updateServiceStateFromPartialDeploy(service, deployment)
		operationErr := fmt.Errorf("failed to configure health check routing for service %s: %w", service.DisplayName(), err)
		return o.checkpointFailure(operationErr, fmt.Sprintf("failed to save health check routing for service %s", service.DisplayName()))
	}

	o.updateServiceStateFromPartialDeploy(service, deployment)
	if persistErr := o.persistStateOnFailure(); persistErr != nil {
		return fmt.Errorf("failed to save health check routing for service %s: %w", service.DisplayName(), persistErr)
	}
	return nil
}

// deleteServiceBootstrapListenerRuleIfPresent removes the ephemeral bootstrap
// listener rule once a real endpoint listener rule owns routing for the service.
func (o *Orchestrator) deleteServiceBootstrapListenerRuleIfPresent(ctx context.Context, serviceID string) {
	if o == nil || serviceID == "" || o.Project == nil {
		return
	}

	srv, ok := o.findServiceByID(serviceID)
	if !ok {
		return
	}
	if !serviceHasBootstrapListenerRule(srv) {
		return
	}

	bound, bindErr := servicebind.BindServiceAssets(srv, o.Project.Assets)
	if bindErr != nil {
		clioutput.WarnNotice(ctx, "could not clean up temporary listener rule for %s: %v", srv.DisplayName(), bindErr)
		return
	}

	provider, err := o.providerForService(bound)
	if err != nil {
		clioutput.WarnNotice(ctx, "could not clean up temporary listener rule for %s: %v", bound.DisplayName(), err)
		return
	}

	networkDeployment := o.networkDeploymentForService(bound)
	deployer := provider.ServiceDeployer(serviceProviderSnapshot(bound))
	if deployer == nil {
		return
	}
	if observable, ok := deployer.(StepObservableServiceDeployer); ok {
		observable.SetDeployStepObserver(func(event deployment.StepEvent) error {
			return o.updateServiceJournalFromStepEvent(bound.ID, state.OperationDelete, event)
		})
	}

	// Prefer isolated delete of the bootstrap rule when the deployer supports it.
	if cleaner, ok := deployer.(ServiceBootstrapListenerRuleCleaner); ok {
		if err := cleaner.DeleteBootstrapListenerRule(ctx, networkDeployment); err != nil {
			clioutput.WarnNotice(ctx, "temporary listener rule cleanup for %s failed: %v", bound.DisplayName(), err)
			return
		}
		o.clearServiceBootstrapListenerRuleFromState(bound.ID)
		if err := o.persistStateOnFailure(); err != nil {
			clioutput.WarnNotice(ctx, "could not persist temporary listener rule cleanup for %s: %v", bound.DisplayName(), err)
		}
		return
	}

	clioutput.WarnNotice(ctx, "temporary listener rule cleanup skipped for %s (provider does not support isolated delete)", bound.DisplayName())
}

// ServiceBootstrapListenerRuleCleaner is optionally implemented by service deployers
// that can remove the ephemeral bootstrap listener rule without a full service delete.
type ServiceBootstrapListenerRuleCleaner interface {
	DeleteBootstrapListenerRule(ctx context.Context, network *NetworkDeployment) error
}

func (o *Orchestrator) findServiceByID(serviceID string) (types.Service, bool) {
	if o.Project == nil {
		return types.Service{}, false
	}
	for i := range o.Project.Services {
		if o.Project.Services[i].ID == serviceID {
			return o.serviceFromStateOrPlan(o.Project.Services[i]), true
		}
	}
	return types.Service{}, false
}

func serviceHasBootstrapListenerRule(srv types.Service) bool {
	if srv.State.DeployJournal == nil || srv.State.DeployJournal.Resources == nil {
		return false
	}
	r, ok := srv.State.DeployJournal.Resources[types.ResourceKeyServiceBootstrapListenerRule]
	return ok && r.ARN != ""
}

func (o *Orchestrator) clearServiceBootstrapListenerRuleFromState(serviceID string) {
	clear := func(srv *types.Service) {
		if srv == nil || srv.State.DeployJournal == nil || srv.State.DeployJournal.Resources == nil {
			return
		}
		delete(srv.State.DeployJournal.Resources, types.ResourceKeyServiceBootstrapListenerRule)
	}
	if o.StateProject != nil {
		if observed := findObservedRuntimeService(o.StateProject.Services, serviceID); observed != nil {
			clear(observed)
			o.refreshServiceView(serviceID)
			return
		}
	}
	if o.Project != nil {
		clear(findRuntimeService(o.Project.Services, serviceID))
	}
}
