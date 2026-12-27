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
)

// cloneDesiredProject isolates mutable plan fields passed to the orchestrator.
// It preserves nil and empty collections and does not change serialized values.
func cloneDesiredProject(project plan.Project) plan.Project {
	project.Meta.UpdatedAt = copyValue(project.Meta.UpdatedAt)
	project.Meta.FirstDeployedAt = copyValue(project.Meta.FirstDeployedAt)
	project.Meta.LastDeployedAt = copyValue(project.Meta.LastDeployedAt)
	project.Network.Foundation.Enabled = copyValue(project.Network.Foundation.Enabled)
	if project.Provider.AWS != nil {
		aws := *project.Provider.AWS
		aws.OperatorRoles = slices.Clone(aws.OperatorRoles)
		project.Provider.AWS = &aws
	}
	project.Models = slices.Clone(project.Models)
	for i := range project.Models {
		model := &project.Models[i]
		model.Meta.UpdatedAt = copyValue(model.Meta.UpdatedAt)
		if model.Resolved != nil {
			resolved := *model.Resolved
			resolved.Source = cloneModelSource(resolved.Source)
			model.Resolved = &resolved
		}
	}
	project.Images = slices.Clone(project.Images)
	for i := range project.Images {
		image := &project.Images[i]
		image.Meta.UpdatedAt = copyValue(image.Meta.UpdatedAt)
		if image.Resolved != nil {
			resolved := *image.Resolved
			resolved.GPU = copyValue(resolved.GPU)
			resolved.Model.Source = cloneModelSource(resolved.Model.Source)
			image.Resolved = &resolved
		}
	}
	project.Services = slices.Clone(project.Services)
	for i := range project.Services {
		service := &project.Services[i]
		service.Meta.UpdatedAt = copyValue(service.Meta.UpdatedAt)
		service.GPU = copyValue(service.GPU)
		service.Logging.Usage.Enabled = copyValue(service.Logging.Usage.Enabled)
	}
	project.Endpoints = slices.Clone(project.Endpoints)
	for i := range project.Endpoints {
		project.Endpoints[i].Meta.UpdatedAt = copyValue(project.Endpoints[i].Meta.UpdatedAt)
	}
	project.Keys = slices.Clone(project.Keys)
	for i := range project.Keys {
		project.Keys[i].Meta.UpdatedAt = copyValue(project.Keys[i].Meta.UpdatedAt)
	}
	return project
}
