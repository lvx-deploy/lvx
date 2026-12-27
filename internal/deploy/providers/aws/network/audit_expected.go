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

import (
	"fmt"

	"lvx-deploy/internal/defaults"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
)

// ExpectedTopology is the normalized AWS intent used by audit predicates.
// It is derived from the network plan, not from journal state.
type ExpectedTopology struct {
	ProjectID string
	Region    string

	Exposure string // internet-facing | internal

	VPC struct {
		Required bool
		CIDR     string
	}

	IGW struct {
		Required bool
	}

	Subnets struct {
		PublicRequired  int
		PrivateRequired int
	}

	RouteTables struct {
		PublicRequired  bool
		PrivateRequired bool
	}

	NAT struct {
		Required       bool
		Mode           common.NATMode
		GatewayCount   int
		PrivateRTCount int
	}

	SecurityGroups struct {
		EdgeRequired bool
		BaseRequired bool
	}

	ALB struct {
		Required bool
	}

	TargetGroup struct {
		Required bool
	}

	ListenerHTTP struct {
		Required bool
	}

	WAF struct {
		Required            bool
		RateLimitPerFiveMin int
		ChatBodySizePolicy  string
	}
}

// BuildExpectedTopology normalizes the desired AWS network topology from plan.
func BuildExpectedTopology(projectID, region string, plan types.NetworkConfig) (ExpectedTopology, error) {
	if projectID == "" {
		return ExpectedTopology{}, fmt.Errorf("project id is required")
	}
	if region == "" {
		return ExpectedTopology{}, fmt.Errorf("network region is required")
	}

	edgeDesired := plan.EdgeDesired()
	zoneCount := plan.FoundationZoneCount()
	natMode := plan.NATMode()

	topo := ExpectedTopology{
		ProjectID: projectID,
		Region:    region,
	}

	topo.VPC.Required = true
	topo.VPC.CIDR = plan.FoundationCIDR()
	topo.IGW.Required = true
	topo.Subnets.PublicRequired = zoneCount
	topo.Subnets.PrivateRequired = zoneCount
	topo.RouteTables.PublicRequired = true
	topo.Exposure = "internet-facing"

	if edgeDesired {
		topo.NAT.Required = true
		topo.NAT.Mode = natMode
		topo.NAT.GatewayCount = common.NATGatewayCount(natMode, zoneCount)
		topo.NAT.PrivateRTCount = common.PrivateRouteTableCount(natMode, zoneCount)
		topo.RouteTables.PrivateRequired = true
		topo.SecurityGroups.EdgeRequired = true
		topo.SecurityGroups.BaseRequired = true
		topo.ALB.Required = true
		topo.ListenerHTTP.Required = true
		topo.TargetGroup.Required = false
		if plan.Edge.WAFEnabled() {
			topo.WAF.Required = true
			topo.WAF.ChatBodySizePolicy = plan.Edge.WAF.ChatBodySizePolicy
			if topo.WAF.ChatBodySizePolicy == "" {
				topo.WAF.ChatBodySizePolicy = "strict"
			}
			topo.WAF.RateLimitPerFiveMin = plan.Edge.WAF.RateLimitPerFiveMin
			if topo.WAF.RateLimitPerFiveMin < 1 {
				topo.WAF.RateLimitPerFiveMin = defaults.DefaultEdgeWAFRateLimitPerFiveMin
			}
		}
	}

	return topo, nil
}
