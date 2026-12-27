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

package planner

import (
	"lvx-deploy/internal/httprouting"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
)

// extendEndpointDiffForStaleRouting queues HTTP endpoints whose persisted ALB routing
// no longer matches the current network edge (for example after edge recreate).
func extendEndpointDiffForStaleRouting(diff *DiffResult) {
	if diff == nil || diff.Plan == nil || diff.State == nil || diff.State.Network == nil {
		return
	}
	network := diff.State.Network
	stateByID := make(map[string]types.Endpoint, len(diff.State.Endpoints))
	for _, e := range diff.State.Endpoints {
		stateByID[e.ID] = e
	}

	for _, planEndpoint := range diff.Plan.Endpoints {
		if planEndpoint.OnDeploy == common.ActionDelete {
			continue
		}
		stateEndpoint, ok := stateByID[planEndpoint.ID]
		if !ok {
			continue
		}
		runtime := planEndpoint
		runtime.State = stateEndpoint.State
		if !httprouting.EndpointEdgeRoutingStale(network, runtime) {
			continue
		}
		if endpointQueuedInDiff(diff.Endpoints, planEndpoint.ID) {
			continue
		}
		diff.Endpoints.ToRewire = append(diff.Endpoints.ToRewire, runtime)
	}
}

func endpointQueuedInDiff(diff EndpointDiff, id string) bool {
	for _, e := range diff.ToCreate {
		if e.ID == id {
			return true
		}
	}
	for _, e := range diff.ToUpdate {
		if e.ID == id {
			return true
		}
	}
	for _, e := range diff.ToRewire {
		if e.ID == id {
			return true
		}
	}
	for _, e := range diff.ToDestroy {
		if e.ID == id {
			return true
		}
	}
	return false
}

func operationListsEndpoint(operations []Operation, endpointID string) bool {
	for _, op := range operations {
		if op.ComponentType != common.ComponentKindEndpoint || op.ComponentID != endpointID {
			continue
		}
		return true
	}
	return false
}
