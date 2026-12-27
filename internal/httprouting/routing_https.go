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

// NetworkHTTPSListenerARN returns the shared edge HTTPS (:443) listener ARN from
// persisted network state (journal first, then edge listener list).
func NetworkHTTPSListenerARN(network *types.Network) string {
	if network == nil || network.State.AWS == nil {
		return ""
	}
	if journal := network.State.AWS.DeployJournal; journal != nil && journal.Resources != nil {
		if arn := strings.TrimSpace(journal.Resources[types.ResourceKeyListenerHTTPS].ARN); arn != "" {
			return arn
		}
	}
	edge := network.State.AWS.Edge
	if edge == nil {
		return ""
	}
	for _, l := range edge.Listeners {
		if l.ARN == "" {
			continue
		}
		proto := strings.ToUpper(strings.TrimSpace(l.Protocol))
		if proto == "HTTPS" || l.Port == 443 {
			return l.ARN
		}
	}
	return ""
}

// EndpointUsesHTTPSCustomHostname reports whether the endpoint uses a custom hostname
// on the shared HTTPS listener.
func EndpointUsesHTTPSCustomHostname(endpoint types.Endpoint) bool {
	return strings.TrimSpace(endpoint.Plan.Hostname) != ""
}

// EndpointHTTPSRoutingCurrent reports whether persisted endpoint state reflects routing
// on the current network HTTPS listener for the planned custom hostname.
func EndpointHTTPSRoutingCurrent(network *types.Network, endpoint types.Endpoint) bool {
	if !EndpointUsesHTTPSCustomHostname(endpoint) {
		return false
	}
	networkListener := NetworkHTTPSListenerARN(network)
	if networkListener == "" {
		return false
	}
	aws := endpoint.State.AWS
	if aws == nil || strings.TrimSpace(aws.ListenerRuleARN) == "" {
		return false
	}
	epListener := strings.TrimSpace(aws.ListenerARN)
	if epListener == "" || epListener != networkListener {
		return false
	}
	wantHost := normalizeALBHost(endpoint.Plan.Hostname)
	if wantHost == "" {
		return false
	}
	epHost := endpointHTTPSHostFromAWS(aws)
	if epHost == "" {
		return true
	}
	return strings.EqualFold(epHost, wantHost)
}

// EndpointHTTPSRoutingStale reports whether a custom-hostname endpoint still has a
// persisted listener rule from a prior edge that no longer matches the current network.
func EndpointHTTPSRoutingStale(network *types.Network, endpoint types.Endpoint) bool {
	if !EndpointUsesHTTPSCustomHostname(endpoint) {
		return false
	}
	if NetworkHTTPSListenerARN(network) == "" {
		return false
	}
	aws := endpoint.State.AWS
	if aws == nil || strings.TrimSpace(aws.ListenerRuleARN) == "" {
		return false
	}
	return !EndpointHTTPSRoutingCurrent(network, endpoint)
}

func endpointHTTPSHostFromAWS(aws *state.EndpointAWS) string {
	if aws == nil {
		return ""
	}
	if h := strings.TrimSpace(aws.Hostname); h != "" {
		return normalizeALBHost(h)
	}
	if h := strings.TrimSpace(aws.TargetHostname); h != "" {
		return normalizeALBHost(h)
	}
	return endpointALBHostFromAWS(aws)
}
