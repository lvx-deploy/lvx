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
	"context"
	"fmt"

	deploymeta "lvx-deploy/internal/deploy/deployment"
	"lvx-deploy/internal/types/state"
)

func (d *Deployer) verifyService(_ context.Context) error {
	if d.service.ID == "" {
		return fmt.Errorf("endpoint %s has no linked service", d.endpoint.DisplayName())
	}
	if d.endpoint.Plan.ServiceID != "" && d.endpoint.Plan.ServiceID != d.service.ID {
		return fmt.Errorf("endpoint %s links to service %s but deployer was bound to %s", d.endpoint.DisplayName(), d.endpoint.Plan.ServiceID, d.service.ID)
	}
	switch d.service.State.Status {
	case state.ServiceStatusActive:
	case state.ServiceStatusDeploying, state.ServiceStatusError:
		if !endpointRoutingAllowsNonActiveService(d.deployMode) {
			return fmt.Errorf("service %s must be ACTIVE before deploying endpoint %s (current status: %s)", d.service.DisplayName(), d.endpoint.DisplayName(), d.service.State.Status)
		}
	default:
		return fmt.Errorf("service %s must be ACTIVE before deploying endpoint %s (current status: %s)", d.service.DisplayName(), d.endpoint.DisplayName(), d.service.State.Status)
	}

	if d.state.TargetGroupARN == "" {
		d.state.TargetGroupARN = serviceTargetGroupARN(d.service)
	}
	if d.state.TargetGroupARN == "" {
		return fmt.Errorf("service %s has no target group ARN; redeploy the service before deploying endpoint %s", d.service.DisplayName(), d.endpoint.DisplayName())
	}
	if d.state.HTTPListenerARN == "" && d.state.ListenerARN == "" {
		return fmt.Errorf("network HTTP listener ARN is required before deploying endpoint %s", d.endpoint.DisplayName())
	}

	return nil
}

func endpointRoutingAllowsNonActiveService(mode deploymeta.EndpointDeployMode) bool {
	return mode == deploymeta.EndpointDeployModeBootstrapRouting ||
		mode == deploymeta.EndpointDeployModePreServiceRewire
}
