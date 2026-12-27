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

package plan

import (
	"strings"
	"testing"

	"lvx-deploy/internal/defaults"
	"lvx-deploy/internal/types/common"
)

func TestDefaultNetwork(t *testing.T) {
	network := DefaultNetwork("", 0)
	if network.Foundation.Cidr != DefaultNetworkCIDR {
		t.Fatalf("cidr = %q, want %q", network.Foundation.Cidr, DefaultNetworkCIDR)
	}
	if network.Foundation.ZoneCount != DefaultNetworkZoneCount {
		t.Fatalf("zone_count = %d, want %d", network.Foundation.ZoneCount, DefaultNetworkZoneCount)
	}
	if network.Foundation.OnDeploy != common.ActionCreate {
		t.Fatalf("on_deploy = %q, want %q", network.Foundation.OnDeploy, common.ActionCreate)
	}
	if network.FoundationEnabled() {
		t.Fatal("expected foundation disabled at init (on_deploy CREATE carries intent)")
	}
	if !network.FoundationDesired() {
		t.Fatal("expected foundation desired at init")
	}
	if network.Edge.Enabled {
		t.Fatal("expected edge disabled at init")
	}
	if network.Edge.OnDeploy != "" {
		t.Fatalf("edge on_deploy = %q, want empty at init", network.Edge.OnDeploy)
	}
	if network.Edge.Egress.NAT.Mode != string(common.NATModeSingle) {
		t.Fatalf("nat mode = %q, want %q", network.Edge.Egress.NAT.Mode, common.NATModeSingle)
	}
	if network.Edge.WAF.RateLimitPerFiveMin != defaults.DefaultEdgeWAFRateLimitPerFiveMin {
		t.Fatalf("waf rate = %d, want default %d", network.Edge.WAF.RateLimitPerFiveMin, defaults.DefaultEdgeWAFRateLimitPerFiveMin)
	}
}

func TestNormalizeNetworkEdge_EmptyModeDefaultsToSingle(t *testing.T) {
	edge := NormalizeNetworkEdge(NetworkEdge{})
	if edge.Egress.NAT.Mode != string(common.NATModeSingle) {
		t.Fatalf("mode = %q, want %q", edge.Egress.NAT.Mode, common.NATModeSingle)
	}
}

func TestValidateNetworkEdgeWAFRateLimitInPlan_RejectsZero(t *testing.T) {
	err := ValidateNetworkEdgeWAFRateLimitInPlan(0)
	if err == nil {
		t.Fatal("expected error for rate 0")
	}
	if !strings.Contains(err.Error(), "cannot be 0") {
		t.Fatalf("error = %q", err.Error())
	}
}

func TestNetworkCIDROrDefault(t *testing.T) {
	if got := NetworkCIDROrDefault(""); got != DefaultNetworkCIDR {
		t.Fatalf("got %q, want %q", got, DefaultNetworkCIDR)
	}
	if got := NetworkCIDROrDefault("10.0.0.0/16"); got != "10.0.0.0/16" {
		t.Fatalf("got %q, want %q", got, "10.0.0.0/16")
	}
}

func TestFoundationDesired_CreateWhileDisabled(t *testing.T) {
	disabled := false
	network := Network{
		Foundation: NetworkFoundation{
			OnDeploy:  common.ActionCreate,
			Enabled:   &disabled,
			Cidr:      DefaultNetworkCIDR,
			ZoneCount: DefaultNetworkZoneCount,
		},
	}
	if !network.FoundationDesired() {
		t.Fatal("expected foundation desired when on_deploy is CREATE")
	}
	if network.FoundationEnabled() {
		t.Fatal("enabled should remain false until deploy completes")
	}
}

func TestFoundationDesired_DeletePending(t *testing.T) {
	enabled := true
	network := Network{
		Foundation: NetworkFoundation{
			OnDeploy:  common.ActionDelete,
			Enabled:   &enabled,
			Cidr:      DefaultNetworkCIDR,
			ZoneCount: DefaultNetworkZoneCount,
		},
	}
	if network.FoundationDesired() {
		t.Fatal("expected foundation not desired while delete is pending")
	}
	if !network.FoundationEnabled() {
		t.Fatal("enabled flag should remain true until deploy completes")
	}
}

func TestNetworkZoneCountOrDefault(t *testing.T) {
	if got := NetworkZoneCountOrDefault(0); got != DefaultNetworkZoneCount {
		t.Fatalf("got %d, want %d", got, DefaultNetworkZoneCount)
	}
	if got := NetworkZoneCountOrDefault(3); got != 3 {
		t.Fatalf("got %d, want %d", got, 3)
	}
}

func TestValidateWAFChatBodySizePolicy(t *testing.T) {
	for _, policy := range []string{"", "strict", "count"} {
		if err := ValidateWAFChatBodySizePolicy(policy); err != nil {
			t.Fatalf("policy %q: %v", policy, err)
		}
	}
	for _, policy := range []string{"COUNT", "invalid", " count"} {
		if err := ValidateWAFChatBodySizePolicy(policy); err == nil {
			t.Fatalf("accepted policy %q", policy)
		}
	}
}
