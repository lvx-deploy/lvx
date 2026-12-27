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

import "lvx-deploy/internal/types"

// EndpointEdgeRoutingCurrent reports whether endpoint ALB routing matches the current
// network edge (HTTP or custom-hostname HTTPS).
func EndpointEdgeRoutingCurrent(network *types.Network, endpoint types.Endpoint) bool {
	if EndpointUsesHTTPEdgeRouting(endpoint) {
		return EndpointHTTPRoutingCurrent(network, endpoint)
	}
	if EndpointUsesHTTPSCustomHostname(endpoint) {
		return EndpointHTTPSRoutingCurrent(network, endpoint)
	}
	return false
}

// EndpointEdgeRoutingStale reports whether the endpoint still has persisted listener
// rules from a prior edge that no longer match the current network edge.
func EndpointEdgeRoutingStale(network *types.Network, endpoint types.Endpoint) bool {
	if EndpointUsesHTTPEdgeRouting(endpoint) {
		return EndpointHTTPRoutingStale(network, endpoint)
	}
	if EndpointUsesHTTPSCustomHostname(endpoint) {
		return EndpointHTTPSRoutingStale(network, endpoint)
	}
	return false
}
