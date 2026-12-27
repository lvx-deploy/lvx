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
	"net"
	"net/url"
	"strings"

	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/state"
)

// NormalizePathPrefix keeps one leading slash and no trailing slash except at root.
func NormalizePathPrefix(raw string) string {
	return "/" + strings.Trim(strings.TrimSpace(raw), "/")
}

// NetworkHTTListenerARN returns the shared edge HTTP (:80) listener ARN from
// persisted network state (journal first, then edge listener list).
func NetworkHTTListenerARN(network *types.Network) string {
	if network == nil || network.State.AWS == nil {
		return ""
	}
	if journal := network.State.AWS.DeployJournal; journal != nil && journal.Resources != nil {
		if arn := strings.TrimSpace(journal.Resources[types.ResourceKeyListenerHTTP].ARN); arn != "" {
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
			continue
		}
		return l.ARN
	}
	return ""
}

// NetworkEdgeLoadBalancerDNS returns the current edge ALB DNS name from network state.
func NetworkEdgeLoadBalancerDNS(network *types.Network) string {
	if network == nil || network.State.AWS == nil {
		return ""
	}
	if journal := network.State.AWS.DeployJournal; journal != nil && journal.Resources != nil {
		if dns := strings.TrimSpace(journal.Resources[types.ResourceKeyALB].DNS); dns != "" {
			return dns
		}
	}
	edge := network.State.AWS.Edge
	if edge == nil || edge.LoadBalancer == nil {
		return ""
	}
	return strings.TrimSpace(edge.LoadBalancer.DNSName)
}

// EndpointUsesHTTPEdgeRouting reports whether the endpoint is exposed on the shared
// HTTP listener (empty hostname). Custom-hostname HTTPS endpoints are out of scope here.
func EndpointUsesHTTPEdgeRouting(endpoint types.Endpoint) bool {
	return strings.TrimSpace(endpoint.Plan.Hostname) == ""
}

// EndpointHTTPRoutingCurrent reports whether persisted endpoint state reflects routing
// on the current network HTTP listener and ALB DNS. Custom-hostname endpoints always
// return false until HTTPS edge handling is implemented.
func EndpointHTTPRoutingCurrent(network *types.Network, endpoint types.Endpoint) bool {
	if !EndpointUsesHTTPEdgeRouting(endpoint) {
		return false
	}
	networkListener := NetworkHTTListenerARN(network)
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
	networkDNS := NetworkEdgeLoadBalancerDNS(network)
	if networkDNS == "" {
		return true
	}
	epHost := endpointALBHostFromAWS(aws)
	if epHost == "" {
		return true
	}
	return strings.EqualFold(epHost, normalizeALBHost(networkDNS))
}

// EndpointHTTPRoutingStale reports whether an HTTP endpoint still has a persisted
// listener rule from a prior edge that no longer matches the current network edge.
// Endpoints without a recorded rule (never deployed or not yet wired) are not stale.
func EndpointHTTPRoutingStale(network *types.Network, endpoint types.Endpoint) bool {
	if !EndpointUsesHTTPEdgeRouting(endpoint) {
		return false
	}
	if NetworkHTTListenerARN(network) == "" {
		return false
	}
	aws := endpoint.State.AWS
	if aws == nil || strings.TrimSpace(aws.ListenerRuleARN) == "" {
		return false
	}
	return !EndpointHTTPRoutingCurrent(network, endpoint)
}

func endpointALBHostFromAWS(aws *state.EndpointAWS) string {
	if aws == nil {
		return ""
	}
	if h := strings.TrimSpace(aws.TargetHostname); h != "" {
		return normalizeALBHost(h)
	}
	raw := strings.TrimSpace(aws.URL)
	if raw == "" {
		return ""
	}
	parsed, err := url.Parse(raw)
	if err != nil {
		return normalizeALBHost(raw)
	}
	if host := strings.TrimSpace(parsed.Host); host != "" {
		return normalizeALBHost(host)
	}
	return normalizeALBHost(raw)
}

func normalizeALBHost(host string) string {
	host = strings.TrimSpace(host)
	host = strings.TrimSuffix(host, ".")
	if host == "" {
		return ""
	}
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	return strings.ToLower(host)
}
