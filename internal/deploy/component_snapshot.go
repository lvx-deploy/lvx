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

	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/state"
)

func serviceProviderSnapshot(service types.Service) types.Service {
	service.Meta.UpdatedAt = copyValue(service.Meta.UpdatedAt)
	service.Plan.GPU = copyValue(service.Plan.GPU)
	service.Plan.Logging.Usage.Enabled = copyValue(service.Plan.Logging.Usage.Enabled)
	service.State.DeployJournal = cloneDeployJournal(service.State.DeployJournal)
	service.State.ReconciledScaling = copyValue(service.State.ReconciledScaling)
	service.State.ReconciledLogging = copyValue(service.State.ReconciledLogging)
	service.State.ReconciledAuthManifest = copyValue(service.State.ReconciledAuthManifest)
	return service
}

// These input copies isolate the deployment session from the caller. Runtime
// views can still share session-owned component state until their transitions
// are migrated to the workspace.
func cloneInputServices(services []state.Service) []state.Service {
	result := slices.Clone(services)
	for i := range result {
		service := &result[i]
		service.Meta.UpdatedAt = copyValue(service.Meta.UpdatedAt)
		if service.AWS != nil {
			aws := *service.AWS
			aws.DeployJournal = cloneDeployJournal(aws.DeployJournal)
			aws.ReconciledScaling = copyValue(aws.ReconciledScaling)
			aws.ReconciledLogging = copyValue(aws.ReconciledLogging)
			aws.ReconciledAuthManifest = copyValue(aws.ReconciledAuthManifest)
			service.AWS = &aws
		}
	}
	return result
}

func cloneInputEndpoints(endpoints []state.Endpoint) []state.Endpoint {
	result := slices.Clone(endpoints)
	for i := range result {
		result[i] = cloneEndpointState(result[i])
	}
	return result
}

func cloneEndpointState(endpoint state.Endpoint) state.Endpoint {
	endpoint.Meta.UpdatedAt = copyValue(endpoint.Meta.UpdatedAt)
	if endpoint.AWS != nil {
		aws := *endpoint.AWS
		aws.CutoverPreviousServices = append([]string(nil), aws.CutoverPreviousServices...)
		aws.DeployJournal = cloneDeployJournal(aws.DeployJournal)
		endpoint.AWS = &aws
	}
	return endpoint
}

func cloneInputKeys(keys []state.Key) []state.Key {
	result := slices.Clone(keys)
	for i := range result {
		result[i] = cloneKeyState(result[i])
	}
	return result
}

func cloneKeyState(key state.Key) state.Key {
	key.Meta.UpdatedAt = copyValue(key.Meta.UpdatedAt)
	if key.AWS != nil {
		aws := *key.AWS
		aws.DeployJournal = cloneDeployJournal(aws.DeployJournal)
		key.AWS = &aws
	}
	return key
}
