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
	"slices"

	"lvx-deploy/internal/httprouting"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/state"
)

// reserveEndpointCutovers persists the old target before any phase can sync
// auth manifests or change routing. A failed deploy can safely retry with the
// same overlap. New service target groups need not exist yet.
func (o *Orchestrator) reserveEndpointCutovers() error {
	if o == nil || o.Project == nil || o.StateProject == nil {
		return nil
	}
	changed := false
	for _, endpoint := range o.Project.Endpoints {
		current := o.endpointFromObservedState(endpoint)
		if endpoint.OnDeploy == common.ActionDelete || current.State.AWS == nil {
			continue
		}
		for _, previousID := range current.State.AWS.CutoverPreviousServices {
			if previousID == endpoint.Plan.ServiceID {
				continue
			}
			for _, other := range o.Project.Endpoints {
				if other.ID != endpoint.ID && other.Plan.ServiceID == previousID &&
					(other.OnDeploy == common.ActionCreate || other.OnDeploy == common.ActionUpdate) {
					return fmt.Errorf("cannot route endpoint %s to service %s while it retains a previous cutover policy", other.DisplayName(), previousID)
				}
			}
		}
	}
	for _, planned := range o.Project.Endpoints {
		if planned.OnDeploy != common.ActionUpdate || planned.Plan.ServiceID == "" {
			continue
		}
		endpoint := o.endpointFromObservedState(planned)
		oldTG := httprouting.EndpointPersistedTargetGroupARN(endpoint)
		if oldTG == "" || endpoint.State.AWS == nil {
			if endpoint.State.Status == state.EndpointStatusActive {
				return fmt.Errorf("cannot update endpoint %s: current target group is unknown", endpoint.DisplayName())
			}
			continue
		}
		oldID := ""
		for _, plannedService := range o.Project.Services {
			service := o.serviceFromStateOrPlan(plannedService)
			if httprouting.ServiceTargetGroupARN(service) != oldTG {
				continue
			}
			if oldID != "" && oldID != service.ID {
				return fmt.Errorf("cannot prepare endpoint %s cutover: old service is ambiguous", endpoint.DisplayName())
			}
			if plannedService.OnDeploy == common.ActionDelete {
				return fmt.Errorf("cannot cut over endpoint %s while the old service is being deleted; delete it after cutover", endpoint.DisplayName())
			}
			oldID = service.ID
		}
		if oldID == "" {
			return fmt.Errorf("cannot prepare endpoint %s cutover: old target service was not found", endpoint.DisplayName())
		}
		if oldID == endpoint.Plan.ServiceID {
			continue
		}
		if o.ExecutionPlan != nil && o.ExecutionPlan.HasNetworkEdgeDelete() && o.ExecutionPlan.HasNetworkEdgeCreate() {
			return fmt.Errorf("cannot retarget endpoint %s while recreating the network edge; perform the changes in separate deploys", endpoint.DisplayName())
		}
		// Retained routes may otherwise shadow another policy on the old
		// service. Require a dedicated old service for this first implementation.
		for _, other := range o.Project.Endpoints {
			if other.ID != endpoint.ID && other.OnDeploy != common.ActionDelete && other.Plan.ServiceID == oldID {
				return fmt.Errorf("cannot cut over endpoint %s while old service has other endpoints", endpoint.DisplayName())
			}
		}
		if slices.Contains(endpoint.State.AWS.CutoverPreviousServices, oldID) {
			continue
		}
		endpoint.State.AWS.CutoverPreviousServices = append(endpoint.State.AWS.CutoverPreviousServices, oldID)
		o.storeObservedEndpoint(endpoint)
		changed = true
	}
	if changed {
		if err := o.persistStateOnFailure(); err != nil {
			return fmt.Errorf("persist cutover auth overlap: %w", err)
		}
	}
	return nil
}

func (o *Orchestrator) prepareEndpointAuthCutover(ctx context.Context, endpoint types.Endpoint) error {
	provider := o.Providers[common.ProviderAWS]
	waiter, ok := provider.(AuthRevisionWaiter)
	if !ok {
		return fmt.Errorf("cannot cut over endpoint %s: provider cannot verify auth readiness", endpoint.DisplayName())
	}
	if err := o.syncAuthManifests(ctx); err != nil {
		return fmt.Errorf("prepare cutover auth policy: %w", err)
	}
	service := findObservedRuntimeService(o.StateProject.Services, endpoint.Plan.ServiceID)
	if service == nil || service.State.ReconciledAuthManifest == nil {
		return fmt.Errorf("cannot cut over endpoint %s: new service auth revision is unavailable", endpoint.DisplayName())
	}
	targetGroup := httprouting.ServiceTargetGroupARN(*service)
	if targetGroup == "" {
		return fmt.Errorf("cannot cut over endpoint %s: new service target group is unavailable", endpoint.DisplayName())
	}
	// A target group without a listener is marked Target.NotInUse by ALB and
	// receives no health checks. Restore the existing internal health route
	// before waiting, including when cutting back to a previous service.
	if !serviceHasBootstrapListenerRule(*service) && !o.cutoverTargetHasListener(targetGroup) {
		plannedService, ok := o.findServiceByID(endpoint.Plan.ServiceID)
		if !ok {
			return fmt.Errorf("cannot cut over endpoint %s: target service is unavailable", endpoint.DisplayName())
		}
		if err := o.deployServiceBootstrapRouting(ctx, plannedService); err != nil {
			return fmt.Errorf("prepare cutover target health: %w", err)
		}
	}
	if err := waiter.WaitForServiceAuthRevision(ctx, endpoint.Plan.ServiceID, targetGroup, service.State.ReconciledAuthManifest.Revision); err != nil {
		return fmt.Errorf("cannot cut over endpoint %s: new service auth policy not confirmed: %w", endpoint.DisplayName(), err)
	}
	return nil
}

func (o *Orchestrator) cutoverTargetHasListener(targetGroup string) bool {
	for _, endpoint := range o.StateProject.Endpoints {
		if endpoint.Status == state.EndpointStatusActive && endpoint.AWS != nil && endpoint.AWS.TargetGroupARN == targetGroup && endpoint.AWS.ListenerRuleARN != "" {
			return true
		}
	}
	return false
}
