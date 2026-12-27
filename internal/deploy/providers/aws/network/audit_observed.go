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
	"context"
	"fmt"
	"lvx-deploy/internal/types/state"

	"lvx-deploy/internal/types"
)

// AuditResult is the AWS reality snapshot used to decide next-step execution.
// Journal is not a source of truth for readiness decisions.
type AuditResult struct {
	Expected      ExpectedTopology
	Observed      ObservedNetworkState
	StepReadiness map[string]bool
}

// ObservedNetworkState represents current provider reality for the network.
type ObservedNetworkState struct {
	VPC                        state.AWSDeployResource
	IGW                        state.AWSDeployResource
	ManagedInternetGateways    []state.AWSDeployResource
	PublicSubnets              []state.AWSDeployResource
	PrivateSubnets             []state.AWSDeployResource
	PublicRouteTable           state.AWSDeployResource
	PublicRoutingReady         bool
	PrivateRoutingReady        bool
	PrivateRouteTables         []state.AWSDeployResource
	NATEIPs                    []state.AWSDeployResource
	NATGateways                []state.AWSDeployResource
	EdgeSecurityGroup          state.AWSDeployResource
	BaseSecurityGroup          state.AWSDeployResource
	ManagedSecurityGroups      []state.AWSDeployResource
	ALB                        state.AWSDeployResource
	ALBDNSName                 string
	TargetGroup                state.AWSDeployResource
	HTTPListener               state.AWSDeployResource
	HTTPSListener              state.AWSDeployResource
	EdgeWAF                    state.AWSDeployResource
	EdgeWAFManagedAssociated   bool
	EdgeWAFRateLimitPerFiveMin int
	EdgeWAFChatBodySizePolicy  string
}

// AuditNetwork loads expected intent and observed AWS reality for the network.
// It merges last-known state handles with tag-based discovery results.
func (d *Deployer) AuditNetwork(ctx context.Context) (*AuditResult, error) {
	expected, err := BuildExpectedTopology(d.provider.ProjectID(), d.provider.Region(), d.network.Plan)
	if err != nil {
		return nil, err
	}

	d.hydrateStateFromJournal(d.network.State.AWSDeployJournal())
	d.hydrateStateFromNetworkFoundation()
	if err := d.discoverAndMergeManagedResources(ctx); err != nil {
		return nil, err
	}

	publicRoutingReady, privateRoutingReady, err := d.reconcileFoundationAgainstAWS(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to reconcile network foundation against AWS: %w", err)
	}
	if err := d.reconcileEdgeAgainstAWS(ctx); err != nil {
		return nil, fmt.Errorf("failed to reconcile network edge against AWS: %w", err)
	}
	if err := d.observeEdgeWAF(ctx); err != nil {
		return nil, fmt.Errorf("failed to observe edge WAF: %w", err)
	}

	observed := observedFromDeploymentState(d.state)
	observed.PublicRoutingReady = publicRoutingReady
	observed.PrivateRoutingReady = privateRoutingReady

	return &AuditResult{
		Expected:      expected,
		Observed:      observed,
		StepReadiness: buildStepReadiness(expected, observed, false),
	}, nil
}

func (d *Deployer) hydrateStateFromNetworkFoundation() {
	awsState := d.network.State.AWS
	if awsState == nil {
		return
	}

	foundation := awsState.Foundation
	if foundation.VPC.ID != "" && d.state.VPCId == "" {
		d.state.VPCId = foundation.VPC.ID
	}
	if foundation.VPC.CIDR != "" && d.state.VPCCIDR == "" {
		d.state.VPCCIDR = foundation.VPC.CIDR
	}
	if foundation.IGW.ID != "" && d.state.InternetGatewayId == "" {
		d.state.InternetGatewayId = foundation.IGW.ID
	}
	if len(foundation.AvailabilityZones) > 0 && len(d.state.AvailabilityZones) == 0 {
		d.state.AvailabilityZones = append([]string(nil), foundation.AvailabilityZones...)
	}
	if d.state.PublicRouteTableId == "" {
		for _, rt := range foundation.RouteTables {
			if rt.Public && rt.ID != "" {
				d.state.PublicRouteTableId = rt.ID
				break
			}
		}
	}
	for _, subnet := range foundation.Subnets {
		if subnet.ID == "" {
			continue
		}
		if subnet.Public {
			d.state.PublicSubnetIds = mergeUniqueStrings(d.state.PublicSubnetIds, []string{subnet.ID})
			if subnet.CIDR != "" {
				d.state.PublicSubnetCIDRs = appendSubnetCIDR(d.state.PublicSubnetIds, d.state.PublicSubnetCIDRs, subnet.ID, subnet.CIDR)
			}
			continue
		}
		d.state.PrivateSubnetIds = mergeUniqueStrings(d.state.PrivateSubnetIds, []string{subnet.ID})
		if subnet.CIDR != "" {
			d.state.PrivateSubnetCIDRs = appendSubnetCIDR(d.state.PrivateSubnetIds, d.state.PrivateSubnetCIDRs, subnet.ID, subnet.CIDR)
		}
	}
}

func appendSubnetCIDR(subnetIDs, cidrs []string, subnetID, cidr string) []string {
	for i, id := range subnetIDs {
		if id != subnetID {
			continue
		}
		if i < len(cidrs) && cidrs[i] != "" {
			return cidrs
		}
		out := append([]string(nil), cidrs...)
		for len(out) <= i {
			out = append(out, "")
		}
		out[i] = cidr
		return out
	}
	return cidrs
}

func (d *Deployer) hydrateStateFromJournal(journal *state.AWSDeployJournal) {
	if journal == nil {
		return
	}

	res := journal.Resources
	if res == nil {
		return
	}

	d.state.VPCId = res[types.ResourceKeyVPC].ID
	d.state.InternetGatewayId = res[types.ResourceKeyIGW].ID
	d.state.LoadBalancerArn = res[types.ResourceKeyALB].ARN
	d.state.LoadBalancerName = res[types.ResourceKeyALB].Name
	d.state.LoadBalancerDNS = res[types.ResourceKeyALB].DNS
	d.state.TargetGroupArn = res[types.ResourceKeyTargetGroup].ARN
	d.state.ALBSGId = res[types.ResourceKeySecGroupALB].ID
	d.state.BaseSGId = res[types.ResourceKeySecGroupBase].ID
	d.state.ListenerArn = res[types.ResourceKeyListenerHTTP].ARN
	d.state.ListenerHTTPSArn = res[types.ResourceKeyListenerHTTPS].ARN
	d.state.WebACLArn = res[types.ResourceKeyEdgeWAF].ARN
	d.state.PublicRouteTableId = res[types.ResourceKeyRouteTable].ID
	hydrateIndexedNATFromJournal(res, d.state)

	d.state.PublicSubnetIds = d.state.PublicSubnetIds[:0]
	for i := 0; ; i++ {
		key := fmt.Sprintf("%s.%d", types.ResourceKeySubnetPublic, i)
		r, ok := res[key]
		if !ok {
			break
		}
		if r.ID != "" {
			d.state.PublicSubnetIds = append(d.state.PublicSubnetIds, r.ID)
		}
	}

	d.state.PrivateSubnetIds = d.state.PrivateSubnetIds[:0]
	for i := 0; ; i++ {
		key := fmt.Sprintf("%s.%d", types.ResourceKeySubnetPrivate, i)
		r, ok := res[key]
		if !ok {
			break
		}
		if r.ID != "" {
			d.state.PrivateSubnetIds = append(d.state.PrivateSubnetIds, r.ID)
		}
	}
}

func observedFromDeploymentState(depState *NetworkDeploymentState) ObservedNetworkState {
	if depState == nil {
		return ObservedNetworkState{}
	}

	observed := ObservedNetworkState{
		VPC:                        state.AWSDeployResource{ID: depState.VPCId},
		IGW:                        state.AWSDeployResource{ID: depState.InternetGatewayId},
		PublicRouteTable:           state.AWSDeployResource{ID: depState.PublicRouteTableId},
		NATEIPs:                    journalResourcesFromIDs(depState.NatEIPAllocationIds),
		NATGateways:                journalResourcesFromIDs(depState.NatGatewayIds),
		PrivateRouteTables:         journalResourcesFromIDs(depState.PrivateRouteTableIds),
		EdgeSecurityGroup:          state.AWSDeployResource{ID: depState.ALBSGId},
		BaseSecurityGroup:          state.AWSDeployResource{ID: depState.BaseSGId},
		ALB:                        state.AWSDeployResource{ARN: depState.LoadBalancerArn},
		ALBDNSName:                 depState.LoadBalancerDNS,
		TargetGroup:                state.AWSDeployResource{ARN: depState.TargetGroupArn},
		HTTPListener:               state.AWSDeployResource{ARN: depState.ListenerArn},
		HTTPSListener:              state.AWSDeployResource{ARN: depState.ListenerHTTPSArn},
		EdgeWAF:                    state.AWSDeployResource{ARN: depState.WebACLArn},
		EdgeWAFManagedAssociated:   depState.EdgeWAFAssociated,
		EdgeWAFRateLimitPerFiveMin: depState.EdgeWAFRateLimitPerFiveMin,
		EdgeWAFChatBodySizePolicy:  depState.EdgeWAFChatBodySizePolicy,
	}

	observed.PublicSubnets = make([]state.AWSDeployResource, 0, len(depState.PublicSubnetIds))
	for _, subnetID := range depState.PublicSubnetIds {
		observed.PublicSubnets = append(observed.PublicSubnets, state.AWSDeployResource{ID: subnetID})
	}

	observed.PrivateSubnets = make([]state.AWSDeployResource, 0, len(depState.PrivateSubnetIds))
	for _, subnetID := range depState.PrivateSubnetIds {
		observed.PrivateSubnets = append(observed.PrivateSubnets, state.AWSDeployResource{ID: subnetID})
	}

	observed.ManagedSecurityGroups = make([]state.AWSDeployResource, 0, len(depState.ManagedSecurityGroupIds))
	for _, sgID := range depState.ManagedSecurityGroupIds {
		observed.ManagedSecurityGroups = append(observed.ManagedSecurityGroups, state.AWSDeployResource{ID: sgID})
	}

	observed.ManagedInternetGateways = make([]state.AWSDeployResource, 0, len(depState.ManagedInternetGatewayIds))
	for _, igwID := range depState.ManagedInternetGatewayIds {
		observed.ManagedInternetGateways = append(observed.ManagedInternetGateways, state.AWSDeployResource{ID: igwID})
	}

	return observed
}

func journalResourcesFromIDs(ids []string) []state.AWSDeployResource {
	out := make([]state.AWSDeployResource, 0, len(ids))
	for _, id := range ids {
		if id != "" {
			out = append(out, state.AWSDeployResource{ID: id})
		}
	}
	return out
}
