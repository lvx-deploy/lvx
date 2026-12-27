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
	"slices"

	"lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

// initializeObservedIdentity fills missing identity on session construction,
// including incomplete observations, without changing already-recorded values.
func initializeObservedIdentity(observed *state.Project, desired plan.Project) {
	if observed.ID == "" {
		observed.ID = desired.ID
	}
	if observed.Name == "" {
		observed.Name = desired.Name
	}
	if observed.Desc == "" {
		observed.Desc = desired.Desc
	}
	if observed.Meta.CreatedAt.IsZero() {
		observed.Meta.CreatedAt = desired.Meta.CreatedAt
	}
}

// cloneObservedProject creates a serialization snapshot. Repository
// normalization can compact journals and trim staging records in this copy
// without changing the deployment session's observed state.
func cloneObservedProject(project state.Project) state.Project {
	project.ActiveDeployment = copyValue(project.ActiveDeployment)
	if project.ActiveDeployment != nil {
		project.ActiveDeployment.Scope = slices.Clone(project.ActiveDeployment.Scope)
	}
	project.Meta.UpdatedAt = copyValue(project.Meta.UpdatedAt)
	project.Meta.FirstDeployedAt = copyValue(project.Meta.FirstDeployedAt)
	project.Meta.LastDeployedAt = copyValue(project.Meta.LastDeployedAt)
	project.Provider = cloneObservedProvider(project.Provider)
	project.Network = cloneInputNetwork(project.Network)
	project.Models = cloneObservedModels(project.Models)
	project.Images = cloneObservedImages(project.Images)
	project.Services = cloneInputServices(project.Services)
	project.Endpoints = cloneInputEndpoints(project.Endpoints)
	project.Keys = cloneInputKeys(project.Keys)
	return project
}
