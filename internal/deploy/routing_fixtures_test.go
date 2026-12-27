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
