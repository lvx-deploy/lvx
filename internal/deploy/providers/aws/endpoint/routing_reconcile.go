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
	"strings"

	deploymeta "lvx-deploy/internal/deploy/deployment"
	"lvx-deploy/internal/httprouting"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/state"
)

// syncEdgeFromNetwork overwrites deploy state with the current shared edge ALB and
// listener ARNs from the bound network (and optional network deployment snapshot).
func (d *Deployer) syncEdgeFromNetwork(network *deploymeta.NetworkDeployment) {
	if d == nil || d.state == nil {
		return
	}
	if network != nil {
		if dns := strings.TrimSpace(network.LoadBalancerURL); dns != "" {
			d.state.LoadBalancerDNS = dns
		}
		if arn := strings.TrimSpace(network.Resources["load_balancer_arn"]); arn != "" {
			d.state.LoadBalancerARN = arn
		}
	}
	if d.networkRef != nil {
		if dns := httprouting.NetworkEdgeLoadBalancerDNS(d.networkRef); dns != "" {
			d.state.LoadBalancerDNS = dns
		}
		if d.networkRef.State.AWS != nil && d.networkRef.State.AWS.Edge != nil && d.networkRef.State.AWS.Edge.LoadBalancer != nil {
			if arn := strings.TrimSpace(d.networkRef.State.AWS.Edge.LoadBalancer.ARN); arn != "" {
				d.state.LoadBalancerARN = arn
			}
		}
	}

	if httprouting.EndpointUsesHTTPEdgeRouting(d.endpoint) {
		if network != nil {
			if arn := strings.TrimSpace(network.ListenerARN); arn != "" {
				d.state.HTTPListenerARN = arn
				d.state.ListenerARN = arn
			}
		}
		if d.networkRef != nil {
			if listener := httprouting.NetworkHTTListenerARN(d.networkRef); listener != "" {
				d.state.HTTPListenerARN = listener
				d.state.ListenerARN = listener
			}
		}
		return
	}
	if !httprouting.EndpointUsesHTTPSCustomHostname(d.endpoint) {
		return
	}
	if network != nil {
		if arn := strings.TrimSpace(network.ListenerHTTPSARN); arn != "" {
			d.state.ListenerHTTPSARN = arn
			d.state.ListenerARN = arn
		}
	}
	if d.networkRef != nil {
		if listener := httprouting.NetworkHTTPSListenerARN(d.networkRef); listener != "" {
			d.state.ListenerHTTPSARN = listener
			d.state.ListenerARN = listener
		}
	}
}

// syncHTTPEdgeFromNetwork is kept for call sites that hydrate HTTP edge fields only.
func (d *Deployer) syncHTTPEdgeFromNetwork(network *deploymeta.NetworkDeployment) {
	d.syncEdgeFromNetwork(network)
}

// reconcileEndpointRoutingAgainstNetwork clears stale listener rule / URL hints when
// persisted endpoint state still references a prior network edge.
func (d *Deployer) reconcileEndpointRoutingAgainstNetwork() {
	if d == nil || d.state == nil || d.networkRef == nil {
		return
	}
	if !httprouting.EndpointUsesHTTPEdgeRouting(d.endpoint) &&
		!httprouting.EndpointUsesHTTPSCustomHostname(d.endpoint) {
		return
	}
	d.syncEdgeFromNetwork(nil)
	if !httprouting.EndpointEdgeRoutingStale(d.networkRef, d.endpoint) {
		return
	}
	d.state.ListenerRuleARN = ""
	d.state.URL = ""
}

func (d *Deployer) edgeRoutingCurrentAfterReconcile() bool {
	if d.networkRef == nil {
		return false
	}
	if !httprouting.EndpointUsesHTTPEdgeRouting(d.endpoint) &&
		!httprouting.EndpointUsesHTTPSCustomHostname(d.endpoint) {
		return false
	}
	return httprouting.EndpointEdgeRoutingCurrent(d.networkRef, d.endpointViewAfterReconcile())
}

func (d *Deployer) httpRoutingCurrentAfterReconcile() bool {
	if !d.edgeRoutingCurrentAfterReconcile() {
		return false
	}
	return d.listenerRuleForwardsToDesiredTargetGroup()
}

func (d *Deployer) listenerRuleForwardsToDesiredTargetGroup() bool {
	desired := strings.TrimSpace(d.state.TargetGroupARN)
	if desired == "" {
		return true
	}
	ruleARN := strings.TrimSpace(d.state.ListenerRuleARN)
	if ruleARN == "" {
		return false
	}
	observed := strings.TrimSpace(d.state.ObservedRuleTargetGroupARN)
	if observed == "" && d.endpoint.State.AWS != nil {
		observed = strings.TrimSpace(d.endpoint.State.AWS.TargetGroupARN)
	}
	if observed == "" {
		return false
	}
	return observed == desired
}

func (d *Deployer) endpointViewAfterReconcile() types.Endpoint {
	ep := d.endpoint
	if ep.State.AWS == nil {
		ep.State.AWS = &state.EndpointAWS{}
	}
	aws := ep.State.AWS
	aws.ListenerARN = d.state.ListenerARN
	aws.ListenerRuleARN = d.state.ListenerRuleARN
	aws.URL = d.state.URL
	if host := strings.TrimSpace(d.state.Hostname); host != "" {
		aws.Hostname = host
	} else if host := strings.TrimSpace(ep.Plan.Hostname); host != "" {
		aws.Hostname = host
	}
	if strings.TrimSpace(d.state.LoadBalancerDNS) != "" && httprouting.EndpointUsesHTTPEdgeRouting(ep) {
		aws.TargetHostname = d.state.LoadBalancerDNS
	}
	return ep
}
