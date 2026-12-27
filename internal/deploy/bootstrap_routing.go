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
	"strings"

	"lvx-deploy/internal/deploy/deployment"
	"lvx-deploy/internal/httprouting"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/state"
)

// ServiceHasHTTPListenerRouting reports whether a non-deleted HTTP endpoint already
// routes (or will route this deploy) to the service's target group on the shared
// HTTP listener. HTTPS-only / WAITING endpoints do not count.
func ServiceHasHTTPListenerRouting(network *types.Network, project types.Project, serviceID string, bootstrappingIDs map[string]struct{}) bool {
	if serviceID == "" {
		return false
	}
	for _, ept := range project.Endpoints {
		if ept.OnDeploy == common.ActionDelete {
			continue
		}
		if ept.Plan.ServiceID != serviceID {
			continue
		}
		if strings.TrimSpace(ept.Plan.Hostname) != "" {
			continue
		}
		if httprouting.EndpointHTTPRoutingCurrent(network, ept) {
			return true
		}
		if endpointNeedsBootstrapRoutingWire(network, ept, bootstrappingIDs) {
			return true
		}
	}
	return false
}

// ServiceNeedsBootstrapListenerRule reports whether a bootstrapping service still
// needs an ephemeral ALB listener rule so ELB target health can succeed.
func ServiceNeedsBootstrapListenerRule(network *types.Network, project types.Project, service types.Service, bootstrappingIDs map[string]struct{}) bool {
	if service.ID == "" {
		return false
	}
	if service.State.Status != state.ServiceStatusDeploying {
		return false
	}
	if _, ok := bootstrappingIDs[service.ID]; !ok {
		return false
	}
	return !ServiceHasHTTPListenerRouting(network, project, service.ID, bootstrappingIDs)
}

// ServiceBootstrapListenerRulePath returns the internal ALB path prefix used for
// ephemeral bootstrap health-check routing (not a user-facing endpoint).
func ServiceBootstrapListenerRulePath(serviceID string) string {
	return deployment.ServiceBootstrapListenerRulePath(serviceID)
}
