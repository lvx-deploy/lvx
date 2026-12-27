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

package state

import (
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

func TestNetwork_YAMLEmptyNotDeployed(t *testing.T) {
	data, err := yaml.Marshal(Network{})
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	got := strings.TrimSpace(string(data))
	if got != "{}" {
		t.Fatalf("marshal empty network = %q, want {}", got)
	}

	incomplete := []byte("status: \"\"\n")
	var n Network
	if err := yaml.Unmarshal(incomplete, &n); err != nil {
		t.Fatalf("unmarshal incomplete empty status: %v", err)
	}
	if n.Deployed() {
		t.Fatal("incomplete status: \"\" should not count as deployed")
	}
}

func TestNetwork_EdgeDeployed(t *testing.T) {
	t.Run("ready status", func(t *testing.T) {
		n := Network{Status: NetworkStatusReady}
		if !n.EdgeDeployed() {
			t.Fatal("expected edge deployed when status is READY")
		}
	})

	t.Run("foundation ready with alb present", func(t *testing.T) {
		n := Network{
			Status: NetworkStatusFoundationReady,
			AWS: &NetworkAWS{
				Edge: NetworkAWSEdge{
					LoadBalancer: &NetworkLoadBalancer{ARN: "arn:aws:elasticloadbalancing:us-west-2:123:loadbalancer/app/test/abc"},
				},
			},
		}
		if !n.EdgeDeployed() {
			t.Fatal("expected edge deployed when ALB is recorded in state")
		}
	})

	t.Run("foundation ready without edge resources", func(t *testing.T) {
		n := Network{
			Status: NetworkStatusFoundationReady,
			AWS:    &NetworkAWS{},
		}
		if n.EdgeDeployed() {
			t.Fatal("expected edge not deployed without edge resources")
		}
	})
}
