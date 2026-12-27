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

package inflight

import (
	"lvx-deploy/internal/planner"
	"lvx-deploy/internal/staging/readiness"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

// operationDeferredDuringInFlight reports whether op is queued behind in-flight work
// and would not run in a resume-only deploy session (e.g. service create while its
// image is still building).
func operationDeferredDuringInFlight(op planner.Operation, inFlight Report, project *types.Project) bool {
	if project == nil {
		return false
	}
	for _, item := range inFlight.ImageBuilds {
		if deferredWhileImageBuild(op, project, item.ID) {
			return true
		}
	}
	for _, item := range inFlight.ModelStaging {
		if deferredWhileModelStaging(op, project, item.ID) {
			return true
		}
	}
	for _, item := range inFlight.ServicesBootstrapping {
		if deferredWhileServiceBootstrap(op, project, item.ID) {
			return true
		}
	}
	return false
}

func deferredWhileImageBuild(op planner.Operation, project *types.Project, buildingImageID string) bool {
	switch op.ComponentType {
	case common.ComponentKindService:
		svc := serviceFromOperation(op, project)
		if svc == nil {
			return false
		}
		imageID := svc.Plan.ImageID
		if imageID == "" {
			return false
		}
		if imageID == buildingImageID {
			return true
		}
		return !stateImageReady(project, imageID)

	case common.ComponentKindEndpoint:
		ept := endpointFromOperation(op, project)
		if ept == nil {
			return false
		}
		return !serviceReadyForEndpoint(project, ept.Plan.ServiceID)

	case common.ComponentKindKey:
		key := keyFromOperation(op, project)
		if key == nil {
			return false
		}
		return !endpointReadyForKey(project, key.Plan.EndpointID)

	case common.ComponentKindImage:
		if op.Action != common.ActionStaging {
			return false
		}
		img, ok := op.Component.(plan.Image)
		if !ok {
			return false
		}
		if op.ComponentID == buildingImageID {
			return false
		}
		return !readiness.ImageBuildModelReady(img, project.Assets.StateModels) ||
			stateImageBuilding(project, op.ComponentID)

	case common.ComponentKindModel:
		return false

	default:
		return false
	}
}

func deferredWhileModelStaging(op planner.Operation, project *types.Project, modelID string) bool {
	switch op.ComponentType {
	case common.ComponentKindImage:
		if op.Action != common.ActionStaging {
			return false
		}
		img, ok := op.Component.(plan.Image)
		if !ok {
			return false
		}
		if img.ModelID == modelID {
			return true
		}
		return !readiness.ImageBuildModelReady(img, project.Assets.StateModels)

	case common.ComponentKindService, common.ComponentKindEndpoint, common.ComponentKindKey:
		return deferredWhileImageBuild(op, project, "") ||
			!modelReadyInState(project, modelID)

	default:
		return false
	}
}

func deferredWhileServiceBootstrap(op planner.Operation, project *types.Project, serviceID string) bool {
	switch op.ComponentType {
	case common.ComponentKindEndpoint:
		ept := endpointFromOperation(op, project)
		if ept == nil {
			return false
		}
		return ept.Plan.ServiceID == serviceID

	case common.ComponentKindKey:
		key := keyFromOperation(op, project)
		if key == nil {
			return false
		}
		ept := findEndpoint(project, key.Plan.EndpointID)
		if ept == nil {
			return false
		}
		return ept.Plan.ServiceID == serviceID

	default:
		return false
	}
}

func serviceFromOperation(op planner.Operation, project *types.Project) *types.Service {
	if svc, ok := op.Component.(types.Service); ok {
		return &svc
	}
	return findService(project, op.ComponentID)
}

func endpointFromOperation(op planner.Operation, project *types.Project) *types.Endpoint {
	if ept, ok := op.Component.(types.Endpoint); ok {
		return &ept
	}
	return findEndpoint(project, op.ComponentID)
}

func keyFromOperation(op planner.Operation, project *types.Project) *types.Key {
	if key, ok := op.Component.(types.Key); ok {
		return &key
	}
	return findKey(project, op.ComponentID)
}

func findService(project *types.Project, id string) *types.Service {
	if project == nil || id == "" {
		return nil
	}
	for i := range project.Services {
		if project.Services[i].ID == id {
			return &project.Services[i]
		}
	}
	return nil
}

func findEndpoint(project *types.Project, id string) *types.Endpoint {
	if project == nil || id == "" {
		return nil
	}
	for i := range project.Endpoints {
		if project.Endpoints[i].ID == id {
			return &project.Endpoints[i]
		}
	}
	return nil
}

func findKey(project *types.Project, id string) *types.Key {
	if project == nil || id == "" {
		return nil
	}
	for i := range project.Keys {
		if project.Keys[i].ID == id {
			return &project.Keys[i]
		}
	}
	return nil
}

func stateImageReady(project *types.Project, imageID string) bool {
	for _, si := range project.Assets.StateImages {
		if si.ID == imageID {
			return si.Status == state.ImageStatusReady
		}
	}
	return false
}

func stateImageBuilding(project *types.Project, imageID string) bool {
	for _, si := range project.Assets.StateImages {
		if si.ID == imageID {
			return state.ImageBuildActive(si)
		}
	}
	return false
}

func modelReadyInState(project *types.Project, modelID string) bool {
	for _, sm := range project.Assets.StateModels {
		if sm.ID == modelID {
			return sm.Status == state.ModelStatusReady
		}
	}
	return false
}

func serviceReadyForEndpoint(project *types.Project, serviceID string) bool {
	svc := findService(project, serviceID)
	if svc == nil {
		return false
	}
	if svc.State.Status != state.ServiceStatusActive {
		if svc.State.Status == state.ServiceStatusDeploying {
			return false
		}
		if svc.State.Status != "" {
			return false
		}
	}
	if svc.Plan.ImageID != "" && !stateImageReady(project, svc.Plan.ImageID) {
		return false
	}
	return svc.State.Status == state.ServiceStatusActive
}

func endpointReadyForKey(project *types.Project, endpointID string) bool {
	ept := findEndpoint(project, endpointID)
	if ept == nil {
		return false
	}
	if ept.State.Status != state.EndpointStatusActive {
		return false
	}
	return serviceReadyForEndpoint(project, ept.Plan.ServiceID)
}
