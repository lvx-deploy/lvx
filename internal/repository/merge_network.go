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

package repository

import (
	"fmt"
	"strings"

	networkpkg "lvx-deploy/internal/network"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
	plantypes "lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

func stateNetworkEdgePopulated(edge state.NetworkAWSEdge) bool {
	if edge.SecurityGroups != nil &&
		(edge.SecurityGroups.LoadBalancerSGID != "" || edge.SecurityGroups.BaseSGID != "") {
		return true
	}
	if edge.LoadBalancer != nil {
		return true
	}
	return len(edge.Listeners) > 0 || len(edge.Certificates) > 0 || edge.WAF != nil
}

func stateJournalHasEdgeResources(journal *state.AWSDeployJournal) bool {
	if journal == nil || journal.Resources == nil {
		return false
	}
	for key := range journal.Resources {
		if strings.HasPrefix(key, "aws.edge.") {
			return true
		}
	}
	return false
}

func planEdgeDesired(n plantypes.Network) bool {
	return n.Edge.Enabled
}

func planFoundationOnDeploy(n plantypes.Network) common.Action {
	return n.Foundation.OnDeploy
}

func planFoundationEnabled(n plantypes.Network) bool {
	return n.FoundationEnabled()
}

func planEdgeOnDeploy(n plantypes.Network) common.Action {
	return n.Edge.OnDeploy
}

func planFoundationCIDR(n plantypes.Network) string {
	return n.Foundation.Cidr
}

func planFoundationZoneCount(n plantypes.Network) int {
	return n.Foundation.ZoneCount
}

// mergeNetwork combines plan and state network into the runtime Network type.
func mergeNetwork(planNet plantypes.Network, stateNet state.Network) *types.Network {
	if !planNet.Configured() && planNet.Foundation.OnDeploy != common.ActionDelete {
		if !stateNet.Deployed() {
			return nil
		}
	}

	networkpkg.ApplyFoundationZoneExpansionIntent(&planNet, stateNet)

	net := &types.Network{}
	net.Plan = types.NetworkConfig{
		Foundation: types.NetworkFoundationConfig{
			OnDeploy:  planFoundationOnDeploy(planNet),
			Enabled:   planFoundationEnabled(planNet),
			CIDR:      planFoundationCIDR(planNet),
			ZoneCount: planFoundationZoneCount(planNet),
		},
		Edge: types.NetworkEdgeConfig{
			OnDeploy: planEdgeOnDeploy(planNet),
			Enabled:  planEdgeDesired(planNet),
			WAF: types.NetworkEdgeWAFConfig{
				Enabled:             planNet.Edge.WAF.Enabled,
				RateLimitPerFiveMin: planNet.Edge.WAF.RateLimitPerFiveMin,
				ChatBodySizePolicy:  planNet.Edge.WAF.ChatBodySizePolicy,
			},
			Egress: types.NetworkEdgeEgressConfig{
				NATMode: common.NATModeOrDefault(planNet.Edge.Egress.NAT.Mode),
			},
		},
	}

	if stateNet.Deployed() || stateNet.AWS != nil {
		if stateNet.AWS != nil {
			planCIDR := planFoundationCIDR(planNet)
			planZoneCount := planFoundationZoneCount(planNet)
			backfillStateNetworkAWSFromJournal(stateNet.AWS, planCIDR, planZoneCount)
		}
		net.State = networkStateFromStateNetwork(stateNet)
	}

	return net
}

func networkStateFromStateNetwork(sn state.Network) types.NetworkState {
	ns := types.NetworkState{
		Status: sn.Status,
	}
	if sn.AWS != nil {
		ns.AWS = networkStateAWSFromState(sn.AWS)
	}
	return ns
}

func networkStateAWSFromState(aws *state.NetworkAWS) *types.NetworkStateAWS {
	if aws == nil {
		return nil
	}
	foundation := aws.Foundation
	result := &types.NetworkStateAWS{
		DeployJournal: aws.DeployJournal,
		Foundation: types.NetworkStateAWSFoundation{
			Readiness: types.NetworkStateAWSFoundationReadiness{
				PublicRouting: foundation.Readiness.PublicRouting,
				UpdatedAt:     foundation.Readiness.UpdatedAt,
			},
			VPC: types.NetworkStateAWSVPC{
				ID:     foundation.VPC.ID,
				CIDR:   foundation.VPC.CIDR,
				Status: foundation.VPC.Status,
			},
			IGW: types.NetworkStateAWSIGW{
				ID:     foundation.IGW.ID,
				Status: foundationIGWStatus(foundation),
			},
			AvailabilityZones: append([]string(nil), foundation.AvailabilityZones...),
			AZCount:           foundation.AZCount,
			Subnets:           translateNetworkSubnets(foundation.Subnets),
			RouteTables:       translateNetworkRouteTables(foundation.RouteTables),
		},
	}
	if stateNetworkEdgePopulated(aws.Edge) {
		edge := &types.NetworkStateAWSEdge{}
		if aws.Edge.SecurityGroups != nil {
			edge.SecurityGroups = types.NetworkStateAWSSecurityGroups{
				LoadBalancerSGID: aws.Edge.SecurityGroups.LoadBalancerSGID,
				BaseSGID:         aws.Edge.SecurityGroups.BaseSGID,
			}
		}
		if aws.Edge.LoadBalancer != nil {
			edge.LoadBalancer = &types.NetworkStateAWSLoadBalancer{
				ARN:     aws.Edge.LoadBalancer.ARN,
				Name:    aws.Edge.LoadBalancer.Name,
				DNSName: aws.Edge.LoadBalancer.DNSName,
				ZoneID:  aws.Edge.LoadBalancer.ZoneID,
				Scheme:  aws.Edge.LoadBalancer.Scheme,
			}
		}
		if len(aws.Edge.Listeners) > 0 {
			edge.Listeners = translateNetworkListeners(aws.Edge.Listeners)
		}
		if len(aws.Edge.Certificates) > 0 {
			edge.Certificates = translateNetworkCertificates(aws.Edge.Certificates)
		}
		if aws.Edge.WAF != nil {
			edge.WAF = &types.NetworkStateAWSWAF{
				ARN:                 aws.Edge.WAF.ARN,
				Associated:          aws.Edge.WAF.Associated,
				RateLimitPerFiveMin: aws.Edge.WAF.RateLimitPerFiveMin,
				ChatBodySizePolicy:  aws.Edge.WAF.ChatBodySizePolicy,
			}
		}
		result.Edge = edge
	}
	return result
}

func stateNetworkToNetwork(sn state.Network) types.Network {
	return types.Network{State: networkStateFromStateNetwork(sn)}
}

func networkToStateNetwork(n *types.Network) state.Network {
	if n == nil {
		return state.Network{}
	}
	sn := state.Network{
		Status: n.State.Status,
	}
	if n.State.AWS != nil {
		sn.AWS = networkStateAWSToState(n.State.AWS)
	}
	return sn
}

// NetworkToPlanNetwork projects runtime network config to the lvx-plan.yaml network block.
func NetworkToPlanNetwork(n *types.Network) plantypes.Network {
	return networkToPlanNetwork(n)
}

func networkToPlanNetwork(n *types.Network) plantypes.Network {
	result := plantypes.Network{}
	if n == nil {
		return result
	}
	result.Foundation = plantypes.NetworkFoundation{
		OnDeploy:  n.Plan.Foundation.OnDeploy,
		Cidr:      n.Plan.Foundation.CIDR,
		ZoneCount: n.Plan.Foundation.ZoneCount,
	}
	enabled := n.Plan.Foundation.Enabled
	result.Foundation.Enabled = &enabled
	result.Edge = plantypes.NormalizeNetworkEdge(plantypes.NetworkEdge{
		OnDeploy: n.Plan.Edge.OnDeploy,
		Enabled:  n.Plan.Edge.Enabled,
		WAF: plantypes.NetworkEdgeWAF{
			Enabled:             n.Plan.Edge.WAF.Enabled,
			RateLimitPerFiveMin: n.Plan.Edge.WAF.RateLimitPerFiveMin,
			ChatBodySizePolicy:  n.Plan.Edge.WAF.ChatBodySizePolicy,
		},
		Egress: plantypes.NetworkEdgeEgress{
			NAT: plantypes.NetworkEdgeEgressNAT{
				Mode: string(n.Plan.Edge.Egress.NATMode),
			},
		},
	})
	return result
}

func networkStateAWSToState(aws *types.NetworkStateAWS) *state.NetworkAWS {
	if aws == nil {
		return nil
	}
	result := &state.NetworkAWS{
		DeployJournal: aws.DeployJournal,
		Foundation: state.NetworkAWSFoundation{
			Readiness: state.NetworkFoundationReadiness{
				PublicRouting: aws.Foundation.Readiness.PublicRouting,
				UpdatedAt:     aws.Foundation.Readiness.UpdatedAt,
			},
			VPC: state.NetworkVPC{
				ID:     aws.Foundation.VPC.ID,
				CIDR:   aws.Foundation.VPC.CIDR,
				Status: aws.Foundation.VPC.Status,
			},
			IGW: state.NetworkIGW{
				ID:     aws.Foundation.IGW.ID,
				Status: aws.Foundation.IGW.Status,
			},
			AvailabilityZones: append([]string(nil), aws.Foundation.AvailabilityZones...),
			AZCount:           aws.Foundation.AZCount,
			Subnets:           translateNetworkSubnetsToState(aws.Foundation.Subnets),
			RouteTables:       translateNetworkRouteTablesToState(aws.Foundation.RouteTables),
		},
	}
	if aws.Edge != nil {
		edge := state.NetworkAWSEdge{
			SecurityGroups: &state.NetworkSecurityGroups{
				LoadBalancerSGID: aws.Edge.SecurityGroups.LoadBalancerSGID,
				BaseSGID:         aws.Edge.SecurityGroups.BaseSGID,
			},
		}
		if aws.Edge.LoadBalancer != nil {
			edge.LoadBalancer = &state.NetworkLoadBalancer{
				ARN:     aws.Edge.LoadBalancer.ARN,
				Name:    aws.Edge.LoadBalancer.Name,
				DNSName: aws.Edge.LoadBalancer.DNSName,
				ZoneID:  aws.Edge.LoadBalancer.ZoneID,
				Scheme:  aws.Edge.LoadBalancer.Scheme,
			}
		}
		if len(aws.Edge.Listeners) > 0 {
			edge.Listeners = translateNetworkListenersToState(aws.Edge.Listeners)
		}
		if len(aws.Edge.Certificates) > 0 {
			edge.Certificates = translateNetworkCertificatesToState(aws.Edge.Certificates)
		}
		if aws.Edge.WAF != nil {
			edge.WAF = &state.NetworkEdgeWAF{
				ARN:                 aws.Edge.WAF.ARN,
				Associated:          aws.Edge.WAF.Associated,
				RateLimitPerFiveMin: aws.Edge.WAF.RateLimitPerFiveMin,
				ChatBodySizePolicy:  aws.Edge.WAF.ChatBodySizePolicy,
			}
		}
		result.Edge = edge
	}
	return result
}

func backfillStateNetworkAWSFromJournal(aws *state.NetworkAWS, planCIDR string, planZoneCount int) {
	if aws == nil || aws.DeployJournal == nil {
		return
	}
	res := aws.DeployJournal.Resources
	if len(res) == 0 {
		return
	}

	foundation := &aws.Foundation
	if foundation.VPC.ID == "" {
		foundation.VPC.ID = res[types.ResourceKeyVPC].ID
	}
	if foundation.VPC.CIDR == "" && planCIDR != "" {
		foundation.VPC.CIDR = planCIDR
	}
	if foundation.IGW.ID == "" {
		foundation.IGW.ID = res[types.ResourceKeyIGW].ID
	}
	if len(foundation.RouteTables) == 0 && res[types.ResourceKeyRouteTable].ID != "" {
		foundation.RouteTables = []state.NetworkRouteTable{{
			ID:     res[types.ResourceKeyRouteTable].ID,
			Public: true,
		}}
	}

	requiresEdge := stateJournalHasEdgeResources(aws.DeployJournal) ||
		res[types.ResourceKeySecGroupALB].ID != "" ||
		res[types.ResourceKeySecGroupBase].ID != "" ||
		res[types.ResourceKeyALB].ARN != "" ||
		res[types.ResourceKeyListenerHTTP].ARN != ""

	if requiresEdge {
		if aws.Edge.SecurityGroups == nil {
			aws.Edge.SecurityGroups = &state.NetworkSecurityGroups{}
		}
		if aws.Edge.SecurityGroups.LoadBalancerSGID == "" {
			aws.Edge.SecurityGroups.LoadBalancerSGID = res[types.ResourceKeySecGroupALB].ID
		}
		if aws.Edge.SecurityGroups.BaseSGID == "" {
			aws.Edge.SecurityGroups.BaseSGID = res[types.ResourceKeySecGroupBase].ID
		}
		if aws.Edge.LoadBalancer == nil && res[types.ResourceKeyALB].ARN != "" {
			aws.Edge.LoadBalancer = &state.NetworkLoadBalancer{
				ARN:     res[types.ResourceKeyALB].ARN,
				Name:    res[types.ResourceKeyALB].Name,
				DNSName: res[types.ResourceKeyALB].DNS,
			}
		} else if aws.Edge.LoadBalancer != nil && aws.Edge.LoadBalancer.Name == "" {
			aws.Edge.LoadBalancer.Name = res[types.ResourceKeyALB].Name
		}
		if len(aws.Edge.Listeners) == 0 && res[types.ResourceKeyListenerHTTP].ARN != "" {
			aws.Edge.Listeners = []state.NetworkListener{{
				ARN:      res[types.ResourceKeyListenerHTTP].ARN,
				Port:     80,
				Protocol: "HTTP",
			}}
		}
		if httpsARN := res[types.ResourceKeyListenerHTTPS].ARN; httpsARN != "" {
			found := false
			for _, l := range aws.Edge.Listeners {
				if l.ARN == httpsARN {
					found = true
					break
				}
			}
			if !found {
				aws.Edge.Listeners = append(aws.Edge.Listeners, state.NetworkListener{
					ARN:      httpsARN,
					Port:     443,
					Protocol: "HTTPS",
				})
			}
		}
		if aws.Edge.WAF == nil && res[types.ResourceKeyEdgeWAF].ARN != "" {
			aws.Edge.WAF = &state.NetworkEdgeWAF{
				ARN:        res[types.ResourceKeyEdgeWAF].ARN,
				Associated: true,
			}
		}
	}

	if len(foundation.Subnets) == 0 {
		for i := 0; ; i++ {
			key := fmt.Sprintf("%s.%d", types.ResourceKeySubnetPublic, i)
			r, ok := res[key]
			if !ok {
				break
			}
			if r.ID != "" {
				foundation.Subnets = append(foundation.Subnets, state.NetworkSubnet{ID: r.ID, Public: true})
			}
		}
		for i := 0; ; i++ {
			key := fmt.Sprintf("%s.%d", types.ResourceKeySubnetPrivate, i)
			r, ok := res[key]
			if !ok {
				break
			}
			if r.ID != "" {
				foundation.Subnets = append(foundation.Subnets, state.NetworkSubnet{ID: r.ID, Public: false})
			}
		}
	}

	if foundation.AZCount == 0 && planZoneCount > 0 {
		foundation.AZCount = planZoneCount
	}
}

func translateNetworkSubnets(subs []state.NetworkSubnet) []types.NetworkStateAWSSubnet {
	result := make([]types.NetworkStateAWSSubnet, len(subs))
	for i, s := range subs {
		result[i] = types.NetworkStateAWSSubnet{
			ID:               s.ID,
			CIDR:             s.CIDR,
			AvailabilityZone: s.AvailabilityZone,
			Public:           s.Public,
			Status:           s.Status,
		}
	}
	return result
}

func translateNetworkSubnetsToState(subs []types.NetworkStateAWSSubnet) []state.NetworkSubnet {
	result := make([]state.NetworkSubnet, len(subs))
	for i, s := range subs {
		result[i] = state.NetworkSubnet{
			ID:               s.ID,
			CIDR:             s.CIDR,
			AvailabilityZone: s.AvailabilityZone,
			Public:           s.Public,
			Status:           s.Status,
		}
	}
	return result
}

func translateNetworkRouteTables(tables []state.NetworkRouteTable) []types.NetworkStateAWSRouteTable {
	result := make([]types.NetworkStateAWSRouteTable, len(tables))
	for i, t := range tables {
		result[i] = types.NetworkStateAWSRouteTable{
			ID:     t.ID,
			Public: t.Public,
			Status: t.Status,
		}
	}
	return result
}

func translateNetworkRouteTablesToState(tables []types.NetworkStateAWSRouteTable) []state.NetworkRouteTable {
	result := make([]state.NetworkRouteTable, len(tables))
	for i, t := range tables {
		result[i] = state.NetworkRouteTable{
			ID:     t.ID,
			Public: t.Public,
			Status: t.Status,
		}
	}
	return result
}

func foundationIGWStatus(f state.NetworkAWSFoundation) state.ResourceNodeStatus {
	if f.IGW.Status != "" {
		return f.IGW.Status
	}
	if f.IGW.ID != "" {
		return state.ResourceNodeStatusReady
	}
	return ""
}

func translateNetworkListeners(listeners []state.NetworkListener) []types.NetworkStateAWSListener {
	result := make([]types.NetworkStateAWSListener, len(listeners))
	for i, l := range listeners {
		result[i] = types.NetworkStateAWSListener{
			ARN:      l.ARN,
			Port:     l.Port,
			Protocol: l.Protocol,
		}
	}
	return result
}

func translateNetworkListenersToState(listeners []types.NetworkStateAWSListener) []state.NetworkListener {
	result := make([]state.NetworkListener, len(listeners))
	for i, l := range listeners {
		result[i] = state.NetworkListener{
			ARN:      l.ARN,
			Port:     l.Port,
			Protocol: l.Protocol,
		}
	}
	return result
}

func translateNetworkCertificates(certs []state.NetworkCertificate) []types.NetworkStateAWSCertificate {
	result := make([]types.NetworkStateAWSCertificate, len(certs))
	for i, c := range certs {
		result[i] = types.NetworkStateAWSCertificate{
			Hostname:              c.Hostname,
			ARN:                   c.ARN,
			Status:                c.Status,
			ValidationRecordName:  c.ValidationRecordName,
			ValidationRecordValue: c.ValidationRecordValue,
			ValidationRecordType:  c.ValidationRecordType,
		}
	}
	return result
}

func translateNetworkCertificatesToState(certs []types.NetworkStateAWSCertificate) []state.NetworkCertificate {
	result := make([]state.NetworkCertificate, len(certs))
	for i, c := range certs {
		result[i] = state.NetworkCertificate{
			Hostname:              c.Hostname,
			ARN:                   c.ARN,
			Status:                c.Status,
			ValidationRecordName:  c.ValidationRecordName,
			ValidationRecordValue: c.ValidationRecordValue,
			ValidationRecordType:  c.ValidationRecordType,
		}
	}
	return result
}

// RuntimeNetworkState projects serialized network state for provider operations.
func RuntimeNetworkState(network state.Network) types.NetworkState {
	return networkStateFromStateNetwork(network)
}

// ObservedNetworkState projects a provider operation's network state for persistence.
func ObservedNetworkState(network types.NetworkState) state.Network {
	return networkToStateNetwork(&types.Network{State: network})
}
