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
	"lvx-deploy/internal/project"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
)

// ProjectDeletePending reports whether the plan marks the whole project for deletion.
func ProjectDeletePending(plan *types.Project) bool {
	return plan != nil && plan.OnDeploy == common.ActionDelete
}

func compareProject(plan, state *types.Project) ProjectDiff {
	if !ProjectDeletePending(plan) {
		return ProjectDiff{}
	}
	diff := ProjectDiff{DeletePending: true}
	if len(project.LiveComponents(liveComponentProject(plan, state))) > 0 {
		return diff
	}
	diff.ToDestroyShell = true
	return diff
}

func liveComponentProject(plan, state *types.Project) types.Project {
	if plan == nil {
		return types.Project{}
	}
	merged := *plan
	if state != nil {
		merged.StateProvider = state.StateProvider
		merged.Assets.StateModels = state.Assets.StateModels
		merged.Assets.StateImages = state.Assets.StateImages
		merged.Services = overlayState(plan.Services, state.Services,
			func(s types.Service) string { return s.ID },
			func(dst *types.Service, src types.Service) { dst.State = src.State },
		)
		merged.Endpoints = overlayState(plan.Endpoints, state.Endpoints,
			func(e types.Endpoint) string { return e.ID },
			func(dst *types.Endpoint, src types.Endpoint) { dst.State = src.State },
		)
		merged.Keys = overlayState(plan.Keys, state.Keys,
			func(k types.Key) string { return k.ID },
			func(dst *types.Key, src types.Key) { dst.State = src.State },
		)
		merged.Network = overlayNetworkState(plan.Network, state.Network)
	}
	return merged
}

func overlayNetworkState(planNetwork, stateNetwork *types.Network) *types.Network {
	if stateNetwork == nil {
		return planNetwork
	}
	if planNetwork == nil {
		network := *stateNetwork
		return &network
	}

	network := *planNetwork
	network.State = stateNetwork.State
	return &network
}

func overlayState[T any](planItems, stateItems []T, id func(T) string, copyState func(*T, T)) []T {
	if len(planItems) == 0 {
		return planItems
	}
	stateByID := make(map[string]T, len(stateItems))
	for _, item := range stateItems {
		stateByID[id(item)] = item
	}
	out := make([]T, len(planItems))
	for i, planItem := range planItems {
		out[i] = planItem
		if stateItem, ok := stateByID[id(planItem)]; ok {
			copyState(&out[i], stateItem)
		}
	}
	return out
}

func recordSuppressedForwardWork(diff *DiffResult) {
	if diff == nil || !diff.Project.DeletePending {
		return
	}
	diff.Project.SuppressedForwardWork = diff.HasForwardIntent()
}

// suppressNonDeleteWork clears create/update/staging intent while project delete is
// pending. Component-level DELETE operations are preserved.
func suppressNonDeleteWork(diff *DiffResult) {
	if diff == nil || !diff.Project.DeletePending {
		return
	}
	diff.SuppressForwardIntent()
}
