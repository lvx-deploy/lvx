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

package types

import (
	"time"

	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

// FoundationPublicRoutingReady reports whether foundation public routing is ready for staging.
func FoundationPublicRoutingReady(n *Network) bool {
	if n == nil || n.State.AWS == nil {
		return false
	}
	return n.State.AWS.Foundation.Readiness.PublicRouting == state.PublicRoutingReady
}

// FoundationRepairNeededLocal reports whether local plan should schedule foundation repair
// based on skeleton readiness and inventory (no AWS calls).
func FoundationRepairNeededLocal(n *Network) bool {
	if n == nil || !n.Plan.FoundationDesired() {
		return false
	}
	if n.Plan.Foundation.OnDeploy == common.ActionCreate {
		return false
	}
	if n.State.Status == "" && (n.State.AWS == nil || n.State.AWS.Foundation.VPC.ID == "") {
		return false
	}
	if FoundationPublicRoutingReady(n) {
		return false
	}
	readiness := state.PublicRoutingPending
	if n.State.AWS != nil {
		readiness = n.State.AWS.Foundation.Readiness.PublicRouting
	}
	switch readiness {
	case state.PublicRoutingDegraded:
		return true
	case state.PublicRoutingPending:
		return foundationInventoryPartial(n)
	case state.PublicRoutingReady:
		return false
	default:
		if n.State.Status == NetworkStatusFoundationReady || n.State.Status == NetworkStatusReady {
			return foundationInventoryPartial(n)
		}
		return n.State.Status != ""
	}
}

func foundationInventoryPartial(n *Network) bool {
	if n == nil || n.State.AWS == nil {
		return true
	}
	f := n.State.AWS.Foundation
	if f.VPC.ID == "" {
		return true
	}
	if f.IGW.ID == "" {
		return true
	}
	publicCount := 0
	for _, sn := range f.Subnets {
		if sn.Public && sn.ID != "" {
			publicCount++
		}
	}
	zoneCount := n.Plan.FoundationZoneCount()
	if zoneCount < 1 {
		zoneCount = plan.DefaultNetworkZoneCount
	}
	if publicCount < zoneCount {
		return true
	}
	for _, rt := range f.RouteTables {
		if rt.Public && rt.ID != "" {
			return false
		}
	}
	return true
}

// NetworkFoundationComplete reports whether foundation is complete for downstream work.
func NetworkFoundationComplete(n *Network) bool {
	if n == nil {
		return false
	}
	if !FoundationPublicRoutingReady(n) {
		return false
	}
	return n.State.Status == NetworkStatusFoundationReady || n.State.Status == NetworkStatusReady
}

// ApplyPublicRoutingReadiness updates foundation readiness from an AWS audit result.
func ApplyPublicRoutingReadiness(n *Network, ready bool, at time.Time) {
	if n == nil {
		return
	}
	if n.State.AWS == nil {
		n.State.AWS = &NetworkStateAWS{}
	}
	if ready {
		n.State.AWS.Foundation.Readiness.PublicRouting = state.PublicRoutingReady
	} else {
		n.State.AWS.Foundation.Readiness.PublicRouting = state.PublicRoutingDegraded
	}
	n.State.AWS.Foundation.Readiness.UpdatedAt = at
}

// MaterializeFoundationSkeleton writes pending foundation nodes for a create/repair op.
func MaterializeFoundationSkeleton(n *Network) {
	if n == nil {
		return
	}
	if n.State.AWS == nil {
		n.State.AWS = &NetworkStateAWS{}
	}
	f := &n.State.AWS.Foundation
	zoneCount := n.Plan.FoundationZoneCount()
	if zoneCount < 1 {
		zoneCount = plan.DefaultNetworkZoneCount
	}
	cidr := n.Plan.FoundationCIDR()

	if f.VPC.Status == "" {
		f.VPC.Status = state.ResourceNodeStatusPending
	}
	if f.VPC.CIDR == "" && cidr != "" {
		f.VPC.CIDR = cidr
	}
	if f.IGW.Status == "" {
		f.IGW.Status = state.ResourceNodeStatusPending
	}
	if f.AZCount == 0 {
		f.AZCount = zoneCount
	}

	publicSubnets := filterPublicSubnets(f.Subnets)
	if len(publicSubnets) < zoneCount {
		for len(publicSubnets) < zoneCount {
			publicSubnets = append(publicSubnets, NetworkStateAWSSubnet{
				Public: true,
				Status: state.ResourceNodeStatusPending,
			})
		}
	}
	f.Subnets = append(publicSubnets, filterPrivateSubnets(f.Subnets)...)

	for i := range f.Subnets {
		if f.Subnets[i].Status == "" {
			if f.Subnets[i].ID != "" {
				f.Subnets[i].Status = state.ResourceNodeStatusReady
			} else {
				f.Subnets[i].Status = state.ResourceNodeStatusPending
			}
		}
	}

	hasPublicRT := false
	for i := range f.RouteTables {
		if f.RouteTables[i].Public {
			hasPublicRT = true
			if f.RouteTables[i].Status == "" {
				if f.RouteTables[i].ID != "" {
					f.RouteTables[i].Status = state.ResourceNodeStatusReady
				} else {
					f.RouteTables[i].Status = state.ResourceNodeStatusPending
				}
			}
		}
	}
	if !hasPublicRT {
		f.RouteTables = append([]NetworkStateAWSRouteTable{{
			Public: true,
			Status: state.ResourceNodeStatusPending,
		}}, f.RouteTables...)
	}

	if f.Readiness.PublicRouting == "" {
		f.Readiness.PublicRouting = state.PublicRoutingPending
	}
}

func filterPublicSubnets(subnets []NetworkStateAWSSubnet) []NetworkStateAWSSubnet {
	var out []NetworkStateAWSSubnet
	for _, sn := range subnets {
		if sn.Public {
			out = append(out, sn)
		}
	}
	return out
}

func filterPrivateSubnets(subnets []NetworkStateAWSSubnet) []NetworkStateAWSSubnet {
	var out []NetworkStateAWSSubnet
	for _, sn := range subnets {
		if !sn.Public {
			out = append(out, sn)
		}
	}
	return out
}

// MarkFoundationNodesReady sets node statuses to ready after a successful foundation deploy.
func MarkFoundationNodesReady(n *Network) {
	if n == nil || n.State.AWS == nil {
		return
	}
	f := &n.State.AWS.Foundation
	if f.VPC.ID != "" {
		f.VPC.Status = state.ResourceNodeStatusReady
	}
	if f.IGW.ID != "" {
		f.IGW.Status = state.ResourceNodeStatusReady
	}
	for i := range f.Subnets {
		if f.Subnets[i].ID != "" {
			f.Subnets[i].Status = state.ResourceNodeStatusReady
		}
	}
	for i := range f.RouteTables {
		if f.RouteTables[i].ID != "" {
			f.RouteTables[i].Status = state.ResourceNodeStatusReady
		}
	}
	f.Readiness.PublicRouting = state.PublicRoutingReady
}

// Deployed reports whether network has been recorded in state.
func (s NetworkState) Deployed() bool {
	return s.Status != ""
}
