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
	"fmt"

	"lvx-deploy/internal/defaults"
	"lvx-deploy/internal/types/common"
)

const (
	minNetworkEdgeWAFRateLimitPerFiveMin = 100
	maxNetworkEdgeWAFRateLimitPerFiveMin = 20_000_000
)

const (
	DefaultNetworkCIDR      = "10.77.0.0/16"
	DefaultNetworkZoneCount = 2
)

type Network struct {
	Foundation NetworkFoundation `json:"foundation" yaml:"foundation"`
	Edge       NetworkEdge       `json:"edge" yaml:"edge"`
}

// Configured reports whether the network has foundation settings in the plan.
func (n Network) Configured() bool {
	return n.Foundation.Cidr != "" || n.Foundation.ZoneCount > 0
}

// FoundationEnabled returns the effective foundation enabled flag from the plan.
func (n Network) FoundationEnabled() bool {
	if n.Foundation.Enabled != nil {
		return *n.Foundation.Enabled
	}
	return common.FoundationEnabledDefault()
}

// FoundationDesired reports whether foundation resources should be provisioned.
func (n Network) FoundationDesired() bool {
	if n.Foundation.OnDeploy == common.ActionDelete {
		return false
	}
	if n.Foundation.OnDeploy == common.ActionCreate || n.Foundation.OnDeploy == common.ActionUpdate {
		return n.Configured()
	}
	return common.FoundationDesired(n.FoundationEnabled(), n.Configured())
}

type NetworkFoundation struct {
	OnDeploy  common.Action `json:"on_deploy,omitempty" yaml:"on_deploy,omitempty"`
	Enabled   *bool         `json:"enabled" yaml:"enabled"`
	Cidr      string        `json:"cidr" yaml:"cidr"`
	ZoneCount int           `json:"zone_count" yaml:"zone_count"`
}

type NetworkEdge struct {
	OnDeploy common.Action     `json:"on_deploy,omitempty" yaml:"on_deploy,omitempty"`
	Enabled  bool              `json:"enabled" yaml:"enabled"`
	WAF      NetworkEdgeWAF    `json:"waf" yaml:"waf"`
	Egress   NetworkEdgeEgress `json:"egress" yaml:"egress"`
}

// NetworkEdgeWAF configures optional AWS WAF on the project ALB.
type NetworkEdgeWAF struct {
	Enabled             bool   `json:"enabled" yaml:"enabled"`
	RateLimitPerFiveMin int    `json:"rate_limit_per_5_min" yaml:"rate_limit_per_5_min"`
	ChatBodySizePolicy  string `json:"chat_body_size_policy,omitempty" yaml:"chat_body_size_policy,omitempty"`
}

type NetworkEdgeEgress struct {
	NAT NetworkEdgeEgressNAT `json:"nat" yaml:"nat"`
}

type NetworkEdgeEgressNAT struct {
	Mode string `json:"mode" yaml:"mode"`
}

// ValidateWAFChatBodySizePolicy validates the optional chat body policy.
func ValidateWAFChatBodySizePolicy(policy string) error {
	if policy != "" && policy != "strict" && policy != "count" {
		return fmt.Errorf("network.edge.waf.chat_body_size_policy must be strict or count")
	}
	return nil
}

// ValidateNetworkEdgeWAFRateLimitInPlan checks network.edge.waf.rate_limit_per_5_min in lvx-plan.yaml.
func ValidateNetworkEdgeWAFRateLimitInPlan(rate int) error {
	if rate == 0 {
		return fmt.Errorf("network.edge.waf.rate_limit_per_5_min cannot be 0 (minimum %d)", minNetworkEdgeWAFRateLimitPerFiveMin)
	}
	if rate < minNetworkEdgeWAFRateLimitPerFiveMin {
		return fmt.Errorf("network.edge.waf.rate_limit_per_5_min must be at least %d", minNetworkEdgeWAFRateLimitPerFiveMin)
	}
	if rate > maxNetworkEdgeWAFRateLimitPerFiveMin {
		return fmt.Errorf("network.edge.waf.rate_limit_per_5_min must be at most %d", maxNetworkEdgeWAFRateLimitPerFiveMin)
	}
	return nil
}

// NormalizeNetworkEdge ensures edge egress NAT fields are populated for plan serialization.
func NormalizeNetworkEdge(edge NetworkEdge) NetworkEdge {
	edge.Egress.NAT.Mode = string(common.NATModeOrDefault(edge.Egress.NAT.Mode))
	return edge
}

// DefaultNetwork returns the initial network block for a new project.
func DefaultNetwork(cidr string, zoneCount int) Network {
	enabled := false
	return Network{
		Foundation: NetworkFoundation{
			OnDeploy:  common.ActionCreate,
			Enabled:   &enabled,
			Cidr:      NetworkCIDROrDefault(cidr),
			ZoneCount: NetworkZoneCountOrDefault(zoneCount),
		},
		Edge: NormalizeNetworkEdge(NetworkEdge{
			WAF: NetworkEdgeWAF{RateLimitPerFiveMin: defaults.DefaultEdgeWAFRateLimitPerFiveMin},
		}),
	}
}

// NetworkCIDROrDefault returns cidr when set, otherwise DefaultNetworkCIDR.
func NetworkCIDROrDefault(cidr string) string {
	if cidr == "" {
		return DefaultNetworkCIDR
	}
	return cidr
}

// NetworkZoneCountOrDefault returns zoneCount when positive, otherwise DefaultNetworkZoneCount.
func NetworkZoneCountOrDefault(zoneCount int) int {
	if zoneCount == 0 {
		return DefaultNetworkZoneCount
	}
	return zoneCount
}
