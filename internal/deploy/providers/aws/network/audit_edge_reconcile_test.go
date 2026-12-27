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

package network

import "testing"

func TestClearEdgeLoadBalancerState(t *testing.T) {
	d := &Deployer{
		state: &NetworkDeploymentState{
			LoadBalancerArn:  "arn:aws:elasticloadbalancing:us-west-2:123:loadbalancer/app/lb/abc",
			LoadBalancerDNS:  "lb.example.com",
			ListenerArn:      "arn:listener-http",
			ListenerHTTPSArn: "arn:listener-https",
			TargetGroupArn:   "arn:targetgroup/tg/abc",
		},
	}

	d.clearEdgeLoadBalancerState()

	if d.state.LoadBalancerArn != "" || d.state.LoadBalancerDNS != "" {
		t.Fatalf("expected load balancer cleared, got arn=%q dns=%q", d.state.LoadBalancerArn, d.state.LoadBalancerDNS)
	}
	if d.state.ListenerArn != "" || d.state.ListenerHTTPSArn != "" || d.state.TargetGroupArn != "" {
		t.Fatalf("expected listener/tg cleared, got http=%q https=%q tg=%q", d.state.ListenerArn, d.state.ListenerHTTPSArn, d.state.TargetGroupArn)
	}
}
