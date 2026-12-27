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

package httprouting

import (
	"strings"

	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/state"
)

// ServiceTargetGroupARN returns the ALB target group ARN recorded for a deployed service.
func ServiceTargetGroupARN(service types.Service) string {
	if service.State.DeployJournal != nil && service.State.DeployJournal.Resources != nil {
		if r, ok := service.State.DeployJournal.Resources[types.ResourceKeyServiceTG]; ok {
			return strings.TrimSpace(r.ARN)
		}
	}
	return ""
}

// EndpointPersistedTargetGroupARN returns the target group ARN last persisted for an endpoint.
func EndpointPersistedTargetGroupARN(endpoint types.Endpoint) string {
	if endpoint.State.AWS != nil {
		if arn := strings.TrimSpace(endpoint.State.AWS.TargetGroupARN); arn != "" {
			return arn
		}
	}
	if endpoint.State.AWS != nil && endpoint.State.AWS.DeployJournal != nil {
		if r, ok := endpoint.State.AWS.DeployJournal.Resources[types.ResourceKeyEndpointTargetGroup]; ok {
			return strings.TrimSpace(r.ARN)
		}
	}
	return ""
}

// EndpointServiceTargetDrift reports whether plan service_id implies a different target
// group than the one persisted for a deployed endpoint (service cutover / retarget).
func EndpointServiceTargetDrift(planProject, stateProject *types.Project, planEndpoint types.Endpoint) bool {
	if planProject == nil || stateProject == nil {
		return false
	}
	serviceID := strings.TrimSpace(planEndpoint.Plan.ServiceID)
	if serviceID == "" {
		return false
	}
	stateEndpoint, ok := findStateEndpoint(stateProject.Endpoints, planEndpoint.ID)
	if !ok {
		return false
	}
	if stateEndpoint.State.Status != state.EndpointStatusActive &&
		stateEndpoint.State.Status != state.EndpointStatusWaiting {
		return false
	}

	service, ok := mergedService(planProject, stateProject, serviceID)
	if !ok {
		return false
	}
	desired := ServiceTargetGroupARN(service)
	if desired == "" {
		return false
	}
	persisted := EndpointPersistedTargetGroupARN(stateEndpoint)
	if persisted == "" {
		return false
	}
	return desired != persisted
}

func findStateEndpoint(endpoints []types.Endpoint, id string) (types.Endpoint, bool) {
	for _, e := range endpoints {
		if e.ID == id {
			return e, true
		}
	}
	return types.Endpoint{}, false
}

func mergedService(planProject, stateProject *types.Project, serviceID string) (types.Service, bool) {
	var svc types.Service
	found := false
	for _, s := range planProject.Services {
		if s.ID == serviceID {
			svc = s
			found = true
			break
		}
	}
	if !found {
		for _, s := range stateProject.Services {
			if s.ID == serviceID {
				svc = s
				found = true
				break
			}
		}
	}
	if !found {
		return types.Service{}, false
	}
	for _, st := range stateProject.Services {
		if st.ID == serviceID {
			svc.State = st.State
			return svc, true
		}
	}
	return svc, true
}
