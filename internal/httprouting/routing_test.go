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
	"testing"

	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/state"
)

const (
	testListenerOld = "arn:aws:elasticloadbalancing:us-west-2:123:listener/app/old/abc/111"
	testListenerNew = "arn:aws:elasticloadbalancing:us-west-2:123:listener/app/new/def/222"
	testRuleOld     = "arn:aws:elasticloadbalancing:us-west-2:123:listener-rule/app/old/abc/111/aaa"
	testALBOldDNS   = "lvx-prj-test1234-edge-alb-427811303.us-west-2.elb.amazonaws.com"
	testALBNewDNS   = "lvx-prj-test1234-edge-alb-782687449.us-west-2.elb.amazonaws.com"
)

func TestNetworkHTTListenerARN_FromJournal(t *testing.T) {
	net := networkWithEdge(testListenerNew, testALBNewDNS)
	net.State.AWS.DeployJournal = &state.AWSDeployJournal{
		Resources: map[string]state.AWSDeployResource{
			types.ResourceKeyListenerHTTP: {ARN: testListenerNew},
		},
	}
	if got := NetworkHTTListenerARN(net); got != testListenerNew {
		t.Fatalf("listener ARN = %q, want %q", got, testListenerNew)
	}
}

func TestNetworkHTTListenerARN_FromEdgeListeners(t *testing.T) {
	net := &types.Network{
		State: types.NetworkState{
			AWS: &types.NetworkStateAWS{
				Edge: &types.NetworkStateAWSEdge{
					Listeners: []types.NetworkStateAWSListener{
						{ARN: testListenerNew, Port: 80, Protocol: "HTTP"},
						{ARN: "arn:https", Port: 443, Protocol: "HTTPS"},
					},
				},
			},
		},
	}
	if got := NetworkHTTListenerARN(net); got != testListenerNew {
		t.Fatalf("listener ARN = %q, want %q", got, testListenerNew)
	}
}

func TestNetworkEdgeLoadBalancerDNS_FromJournalAndEdge(t *testing.T) {
	net := networkWithEdge(testListenerNew, testALBNewDNS)
	net.State.AWS.DeployJournal = &state.AWSDeployJournal{
		Resources: map[string]state.AWSDeployResource{
			types.ResourceKeyALB: {DNS: testALBNewDNS},
		},
	}
	if got := NetworkEdgeLoadBalancerDNS(net); got != testALBNewDNS {
		t.Fatalf("ALB DNS = %q, want %q", got, testALBNewDNS)
	}

	net.State.AWS.DeployJournal = nil
	if got := NetworkEdgeLoadBalancerDNS(net); got != testALBNewDNS {
		t.Fatalf("ALB DNS from edge = %q, want %q", got, testALBNewDNS)
	}
}

func TestEndpointHTTPRoutingCurrent_WiredOnCurrentEdge(t *testing.T) {
	net := networkWithEdge(testListenerNew, testALBNewDNS)
	ept := httpEndpoint(testListenerNew, testRuleOld, testALBNewDNS)

	if !EndpointHTTPRoutingCurrent(net, ept) {
		t.Fatal("expected current routing when listener and DNS match network edge")
	}
	if EndpointHTTPRoutingStale(net, ept) {
		t.Fatal("expected not stale when routing is current")
	}
}

func TestEndpointHTTPRoutingStale_ListenerMismatchAfterEdgeRecreate(t *testing.T) {
	net := networkWithEdge(testListenerNew, testALBNewDNS)
	ept := httpEndpoint(testListenerOld, testRuleOld, testALBOldDNS)

	if EndpointHTTPRoutingCurrent(net, ept) {
		t.Fatal("expected not current when endpoint listener is from prior edge")
	}
	if !EndpointHTTPRoutingStale(net, ept) {
		t.Fatal("expected stale when rule/listener/URL point at old edge")
	}
}

func TestEndpointHTTPRoutingStale_DNSMismatchSameListener(t *testing.T) {
	net := networkWithEdge(testListenerNew, testALBNewDNS)
	ept := httpEndpoint(testListenerNew, testRuleOld, testALBOldDNS)

	if EndpointHTTPRoutingCurrent(net, ept) {
		t.Fatal("expected not current when ALB DNS in state does not match network")
	}
	if !EndpointHTTPRoutingStale(net, ept) {
		t.Fatal("expected stale when URL/target hostname still reference old ALB")
	}
}

func TestEndpointHTTPRouting_NoFootprintNotStale(t *testing.T) {
	net := networkWithEdge(testListenerNew, testALBNewDNS)
	ept := types.Endpoint{Plan: types.EndpointConfig{ServiceID: "srv-1"}}

	if EndpointHTTPRoutingStale(net, ept) {
		t.Fatal("endpoint with no AWS routing footprint should not be stale")
	}
	if EndpointHTTPRoutingCurrent(net, ept) {
		t.Fatal("endpoint with no rule should not be current")
	}
}

func TestEndpointHTTPRouting_MissingRuleNotCurrent(t *testing.T) {
	net := networkWithEdge(testListenerNew, testALBNewDNS)
	ept := httpEndpoint(testListenerNew, "", testALBNewDNS)
	ept.State.AWS.ListenerRuleARN = ""

	if EndpointHTTPRoutingCurrent(net, ept) {
		t.Fatal("expected not current without listener rule ARN")
	}
	if EndpointHTTPRoutingStale(net, ept) {
		t.Fatal("listener without rule is not stale (never fully wired)")
	}
}

func TestEndpointHTTPRouting_HTTPSOutOfScope(t *testing.T) {
	net := networkWithEdge(testListenerNew, testALBNewDNS)
	ept := httpEndpoint(testListenerOld, testRuleOld, testALBOldDNS)
	ept.Plan.Hostname = "api.example.com"

	if EndpointHTTPRoutingStale(net, ept) {
		t.Fatal("HTTPS/custom hostname endpoints are out of scope for HTTP stale helper")
	}
	if EndpointHTTPRoutingCurrent(net, ept) {
		t.Fatal("HTTPS/custom hostname endpoints are out of scope for HTTP current helper")
	}
}

func networkWithEdge(httpListener, albDNS string) *types.Network {
	return &types.Network{
		State: types.NetworkState{
			AWS: &types.NetworkStateAWS{
				Edge: &types.NetworkStateAWSEdge{
					LoadBalancer: &types.NetworkStateAWSLoadBalancer{DNSName: albDNS},
					Listeners: []types.NetworkStateAWSListener{
						{ARN: httpListener, Port: 80, Protocol: "HTTP"},
					},
				},
			},
		},
	}
}

func httpEndpoint(listenerARN, ruleARN, albDNS string) types.Endpoint {
	return types.Endpoint{
		Plan: types.EndpointConfig{ServiceID: "srv-1"},
		State: state.Endpoint{
			Status: state.EndpointStatusActive,
			AWS: &state.EndpointAWS{
				ListenerARN:     listenerARN,
				ListenerRuleARN: ruleARN,
				TargetHostname:  albDNS,
				URL:             "http://" + albDNS + "/",
			},
		},
	}
}
