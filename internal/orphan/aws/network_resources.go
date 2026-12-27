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

package aws

import (
	"strings"

	"lvx-deploy/internal/types/state"
)

// NetworkResources lists network foundation handles recorded in lvx-state.yaml.
type NetworkResources struct {
	VPCID             string
	InternetGatewayID string
	RouteTableIDs     map[string]struct{}
	// HTTPSListenerARN is the shared ALB HTTPS listener, when present in state.
	HTTPSListenerARN string
}

// NetworkResourcesFromState extracts canonical network resource IDs from state.
func NetworkResourcesFromState(sp state.Project) NetworkResources {
	resources := NetworkResources{
		RouteTableIDs: make(map[string]struct{}),
	}
	if sp.Network.AWS == nil {
		return resources
	}

	foundation := sp.Network.AWS.Foundation
	resources.VPCID = strings.TrimSpace(foundation.VPC.ID)
	resources.InternetGatewayID = strings.TrimSpace(foundation.IGW.ID)
	for _, rt := range foundation.RouteTables {
		rtID := strings.TrimSpace(rt.ID)
		if rtID != "" {
			resources.RouteTableIDs[rtID] = struct{}{}
		}
	}
	for _, listener := range sp.Network.AWS.Edge.Listeners {
		arn := strings.TrimSpace(listener.ARN)
		if arn == "" {
			continue
		}
		if strings.EqualFold(listener.Protocol, "HTTPS") || listener.Port == 443 {
			resources.HTTPSListenerARN = arn
			break
		}
	}
	return resources
}

func (n NetworkResources) HasRouteTable(routeTableID string) bool {
	routeTableID = strings.TrimSpace(routeTableID)
	if routeTableID == "" {
		return false
	}
	_, ok := n.RouteTableIDs[routeTableID]
	return ok
}
