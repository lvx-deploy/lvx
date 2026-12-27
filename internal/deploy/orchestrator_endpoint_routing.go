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

	"lvx-deploy/internal/httprouting"
	"lvx-deploy/internal/repository"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/state"
)

// deployEndpointRoutingInfra rewires endpoint ALB routing on the current network edge.
func (o *Orchestrator) deployEndpointRoutingInfra(ctx context.Context) error {
	if err := o.ensureNetworkEdgeReadyForEndpointDeploy(); err != nil {
		return err
	}
	for _, endpoint := range o.Project.Endpoints {
		if !o.endpointNeedsPreServiceRoutingDeploy(endpoint) {
			continue
		}
		if err := o.deployEndpointPreServiceRouting(ctx, endpoint); err != nil {
			return err
		}
	}
	return nil
}

func (o *Orchestrator) ensureNetworkEdgeReadyForEndpointDeploy() error {
	if o.Project.Network == nil || !o.Project.Network.Plan.EdgeDesired() {
		return nil
	}
	if types.NetworkEdgeComplete(o.observedRuntimeNetwork()) {
		return nil
	}
	return fmt.Errorf("network edge is not ready; wait for edge deploy to complete or fix network journal errors")
}

func (o *Orchestrator) runtimeEndpoint(planEndpoint types.Endpoint) types.Endpoint {
	ep := planEndpoint
	if o.StateProject == nil {
		return ep
	}
	for _, st := range o.StateProject.Endpoints {
		if st.ID == ep.ID {
			ep.State = cloneEndpointState(st)
			break
		}
	}
	return ep
}

func (o *Orchestrator) endpointScheduledForRewire(endpointID string) bool {
	if o.ExecutionPlan == nil || endpointID == "" {
		return false
	}
	for _, ept := range o.ExecutionPlan.Diff.Endpoints.ToRewire {
		if ept.ID == endpointID {
			return true
		}
	}
	return false
}

// endpointNeedsEdgeRoutingInfraDeploy reports whether the endpoint ALB listener/rule
// must be reconciled against the current network edge (stale edge or scheduled rewire).
func (o *Orchestrator) endpointNeedsEdgeRoutingInfraDeploy(planEndpoint types.Endpoint) bool {
	if planEndpoint.OnDeploy == common.ActionDelete || planEndpoint.OnDeploy == common.ActionNoop {
		return false
	}
	if o.StateProject == nil || o.observedRuntimeNetwork() == nil {
		return false
	}
	network := o.observedRuntimeNetwork()
	runtime := o.runtimeEndpoint(planEndpoint)
	if httprouting.EndpointEdgeRoutingStale(network, runtime) {
		return true
	}
	return o.endpointScheduledForRewire(planEndpoint.ID) &&
		!httprouting.EndpointEdgeRoutingCurrent(network, runtime)
}

func (o *Orchestrator) endpointNeedsServiceTargetRetarget(planEndpoint types.Endpoint) bool {
	if planEndpoint.OnDeploy == common.ActionDelete || planEndpoint.OnDeploy == common.ActionNoop {
		return false
	}
	snapshot := repository.RuntimeFromState(*o.StateProject)
	return httprouting.EndpointServiceTargetDrift(o.Project, &snapshot, planEndpoint)
}

// endpointNeedsRoutingInfraDeploy reports whether the endpoint needs a full AWS routing
// deploy (listener rule + URL), not a metadata-only plan update.
func (o *Orchestrator) endpointNeedsRoutingInfraDeploy(planEndpoint types.Endpoint) bool {
	return o.endpointNeedsEdgeRoutingInfraDeploy(planEndpoint) ||
		o.endpointNeedsServiceTargetRetarget(planEndpoint)
}

func (o *Orchestrator) endpointNeedsMetadataOnlyUpdate(planEndpoint types.Endpoint) bool {
	if planEndpoint.OnDeploy != common.ActionUpdate {
		return false
	}
	if o.endpointFromObservedState(planEndpoint).State.Status != state.EndpointStatusActive {
		return false
	}
	return !o.endpointNeedsRoutingInfraDeploy(planEndpoint)
}

func (o *Orchestrator) endpointNeedsPreServiceRoutingDeploy(planEndpoint types.Endpoint) bool {
	if planEndpoint.OnDeploy == common.ActionCreate {
		return false
	}
	if o.endpointNeedsServiceTargetRetarget(planEndpoint) {
		return false
	}
	// A new service may not have a target group yet, so target drift alone
	// cannot identify a reserved cutover before its service phase completes.
	if planEndpoint.OnDeploy == common.ActionUpdate {
		endpoint := o.endpointFromObservedState(planEndpoint)
		if endpoint.State.AWS != nil && len(endpoint.State.AWS.CutoverPreviousServices) > 0 {
			if endpoint.State.Status != state.EndpointStatusActive {
				return false
			}
			service, err := o.serviceForEndpoint(planEndpoint)
			if err != nil || httprouting.ServiceTargetGroupARN(service) == "" {
				return false
			}
		}
	}
	// Service retarget runs in the endpoint phase after services (new TG must exist).
	return o.endpointNeedsEdgeRoutingInfraDeploy(planEndpoint)
}

func (o *Orchestrator) hasEndpointsNeedingPreServiceRoutingDeploy() bool {
	if o == nil || o.Project == nil {
		return false
	}
	for _, endpoint := range o.Project.Endpoints {
		if o.endpointNeedsPreServiceRoutingDeploy(endpoint) {
			return true
		}
	}
	return false
}

func (o *Orchestrator) hasEndpointDeployPhaseWork() bool {
	if o.ExecutionPlan != nil {
		d := o.ExecutionPlan.Diff.Endpoints
		if len(d.ToCreate)+len(d.ToUpdate)+len(d.ToRewire) > 0 {
			return true
		}
	}
	return o.hasEndpointsNeedingDeploy()
}

func (o *Orchestrator) endpointDeployAction(endpoint types.Endpoint) common.Action {
	if endpoint.OnDeploy != "" && endpoint.OnDeploy != common.ActionNoop {
		return endpoint.OnDeploy
	}
	if o.endpointNeedsRoutingInfraDeploy(endpoint) {
		return common.ActionUpdate
	}
	return common.ActionCreate
}
