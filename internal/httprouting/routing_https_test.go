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
	testHTTPSListenerOld = "arn:aws:elasticloadbalancing:us-west-2:123:listener/app/old/abc/https-old"
	testHTTPSListenerNew = "arn:aws:elasticloadbalancing:us-west-2:123:listener/app/new/def/https-new"
)

func TestEndpointHTTPSRoutingCurrent_WiredOnCurrentEdge(t *testing.T) {
	net := networkWithHTTPAndHTTPS(testHTTPSListenerNew, testListenerNew, testALBNewDNS)
	ept := httpsEndpoint(testHTTPSListenerNew, testRuleOld, "api.example.com")

	if !EndpointHTTPSRoutingCurrent(net, ept) {
		t.Fatal("expected current HTTPS routing when listener and hostname match")
	}
	if EndpointHTTPSRoutingStale(net, ept) {
		t.Fatal("expected not stale when routing is current")
	}
	if !EndpointEdgeRoutingCurrent(net, ept) {
		t.Fatal("expected edge routing current for HTTPS endpoint")
	}
}

func TestEndpointHTTPSRoutingStale_ListenerMismatchAfterEdgeRecreate(t *testing.T) {
	net := networkWithHTTPAndHTTPS(testHTTPSListenerNew, testListenerNew, testALBNewDNS)
	ept := httpsEndpoint(testHTTPSListenerOld, testRuleOld, "api.example.com")

	if EndpointHTTPSRoutingCurrent(net, ept) {
		t.Fatal("expected not current when HTTPS listener is from prior edge")
	}
	if !EndpointHTTPSRoutingStale(net, ept) {
		t.Fatal("expected stale HTTPS routing after edge recreate")
	}
	if !EndpointEdgeRoutingStale(net, ept) {
		t.Fatal("expected edge routing stale for HTTPS endpoint")
	}
}

func networkWithHTTPAndHTTPS(httpsListener, httpListener, albDNS string) *types.Network {
	return &types.Network{
		State: types.NetworkState{
			AWS: &types.NetworkStateAWS{
				Edge: &types.NetworkStateAWSEdge{
					LoadBalancer: &types.NetworkStateAWSLoadBalancer{DNSName: albDNS},
					Listeners: []types.NetworkStateAWSListener{
						{ARN: httpListener, Port: 80, Protocol: "HTTP"},
						{ARN: httpsListener, Port: 443, Protocol: "HTTPS"},
					},
				},
			},
		},
	}
}

func httpsEndpoint(listenerARN, ruleARN, hostname string) types.Endpoint {
	return types.Endpoint{
		Plan: types.EndpointConfig{ServiceID: "srv-1", Hostname: hostname},
		State: state.Endpoint{
			Status: state.EndpointStatusActive,
			AWS: &state.EndpointAWS{
				ListenerARN:     listenerARN,
				ListenerRuleARN: ruleARN,
				Hostname:        hostname,
				URL:             "https://" + hostname + "/",
			},
		},
	}
}
