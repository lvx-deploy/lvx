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

package endpoint

import (
	"fmt"

	"lvx-deploy/internal/command"
	"lvx-deploy/internal/httprouting"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/state"
)

func reassignEndpointService(endpoint *types.Endpoint, project types.Project, serviceRef string) error {
	if endpoint == nil {
		return fmt.Errorf("endpoint is required")
	}
	srv, err := command.ResolveComponentRef(
		project.Services,
		serviceRef,
		func(s types.Service) string { return s.ID },
		func(s types.Service) string { return s.Plan.Name },
		"service",
	)
	if err != nil {
		return err
	}
	if srv == nil {
		return fmt.Errorf("service with ID, name, or prefix %q not found in project", serviceRef)
	}
	if srv.OnDeploy == common.ActionDelete {
		return fmt.Errorf("service %q is planned for deletion; choose another service or restore it first", srv.DisplayName())
	}
	if srv.ID == endpoint.Plan.ServiceID {
		return fmt.Errorf("endpoint %s already routes to service %s", endpoint.DisplayName(), srv.DisplayName())
	}
	for i := range project.Services {
		if project.Services[i].ID == srv.ID {
			srv.State = project.Services[i].State
			break
		}
	}
	if endpointRequiresDeployedTarget(endpoint) && httprouting.ServiceTargetGroupARN(*srv) == "" {
		return fmt.Errorf(
			"service %s has not been deployed yet (no target group); deploy it until ACTIVE before retargeting endpoint %s",
			srv.DisplayName(),
			endpoint.DisplayName(),
		)
	}
	endpoint.Plan.ServiceID = srv.ID
	return nil
}

func endpointRequiresDeployedTarget(endpoint *types.Endpoint) bool {
	if endpoint == nil {
		return false
	}
	switch endpoint.State.Status {
	case state.EndpointStatusActive, state.EndpointStatusWaiting:
		return true
	default:
		return false
	}
}
