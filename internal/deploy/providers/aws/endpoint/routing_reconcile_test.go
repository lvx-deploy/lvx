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

func TestReconcileEndpointRoutingAgainstNetwork_ClearsStaleRule(t *testing.T) {
	net := networkFixture(testListenerNew, testALBNewDNS)
	d := &Deployer{
		networkRef: net,
		endpoint:   staleHTTPEndpointFixture(),
		state:      &EndpointDeploymentState{},
	}
	d.hydrateEndpointStateFromJournal(d.endpoint.State)
	d.reconcileEndpointRoutingAgainstNetwork()

	if d.state.ListenerRuleARN != "" {
		t.Fatalf("expected stale listener rule cleared, got %q", d.state.ListenerRuleARN)
	}
	if d.state.ListenerARN != testListenerNew {
		t.Fatalf("listener ARN = %q, want current edge listener", d.state.ListenerARN)
	}
	if d.state.LoadBalancerDNS != testALBNewDNS {
		t.Fatalf("load balancer DNS = %q, want current edge DNS", d.state.LoadBalancerDNS)
	}
	if d.state.URL != "" {
		t.Fatal("expected stale URL cleared")
	}
}

func TestReconcileEndpointRoutingAgainstNetwork_ClearsStaleHTTPSRule(t *testing.T) {
	const (
		httpsListenerOld = "arn:aws:elasticloadbalancing:us-west-2:123:listener/app/old/abc/https-old"
		httpsListenerNew = "arn:aws:elasticloadbalancing:us-west-2:123:listener/app/new/def/https-new"
	)
	net := networkFixtureHTTPS(httpsListenerNew, testALBNewDNS)
	d := &Deployer{
		networkRef: net,
		endpoint: types.Endpoint{
			ID:   "ept-https",
			Plan: types.EndpointConfig{ServiceID: "srv-1", Hostname: "api.example.com"},
			State: state.Endpoint{
				AWS: &state.EndpointAWS{
					ListenerARN:     httpsListenerOld,
					ListenerRuleARN: testRuleOld,
					Hostname:        "api.example.com",
					URL:             "https://api.example.com/",
				},
			},
		},
		state: &EndpointDeploymentState{},
	}
	d.hydrateEndpointStateFromJournal(d.endpoint.State)
	d.reconcileEndpointRoutingAgainstNetwork()

	if d.state.ListenerRuleARN != "" {
		t.Fatalf("expected stale HTTPS listener rule cleared, got %q", d.state.ListenerRuleARN)
	}
	if d.state.ListenerARN != httpsListenerNew {
		t.Fatalf("HTTPS listener ARN = %q, want %q", d.state.ListenerARN, httpsListenerNew)
	}
	if d.state.URL != "" {
		t.Fatal("expected stale HTTPS URL cleared")
	}
}

func networkFixtureHTTPS(httpsListener, albDNS string) *types.Network {
	return &types.Network{
		State: types.NetworkState{
			AWS: &types.NetworkStateAWS{
				Edge: &types.NetworkStateAWSEdge{
					LoadBalancer: &types.NetworkStateAWSLoadBalancer{DNSName: albDNS},
					Listeners: []types.NetworkStateAWSListener{
						{ARN: httpsListener, Port: 443, Protocol: "HTTPS"},
					},
				},
			},
		},
	}
}

func TestBuildEndpointStepReadiness_StaleHTTPRuleNeedsCreate(t *testing.T) {
	ready := buildEndpointStepReadiness(ObservedEndpointState{
		ListenerRule: state.AWSDeployResource{ARN: testRuleOld},
		URL:          "http://" + testALBOldDNS,
	}, types.Endpoint{}, false, false)

	if ready[types.StepAWSEndpointListenerRuleCreate] {
		t.Fatal("stale HTTP routing must re-run listener rule create")
	}
}

func networkFixture(httpListener, albDNS string) *types.Network {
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

func staleHTTPEndpointFixture() types.Endpoint {
	return types.Endpoint{
		ID:   "ept-1",
		Plan: types.EndpointConfig{ServiceID: "srv-1"},
		State: state.Endpoint{
			AWS: &state.EndpointAWS{
				ListenerARN:     testListenerOld,
				ListenerRuleARN: testRuleOld,
				TargetHostname:  testALBOldDNS,
				URL:             "http://" + testALBOldDNS + "/",
			},
		},
	}
}
