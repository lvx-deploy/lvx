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
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/state"
)

func buildStepReadiness(expected ExpectedTopology, observed ObservedNetworkState, foundationDeleting bool) map[string]bool {
	privateAssociationsReady := !expected.RouteTables.PrivateRequired ||
		observed.PrivateRoutingReady

	readiness := map[string]bool{
		types.StepAWSDeployStart: true,
		types.StepAWSDeleteStart: true,
		types.StepAWSCreateVPC:   !expected.VPC.Required || isPresentID(observed.VPC),
		types.StepAWSCreateIGW:   !expected.IGW.Required || (isPresentID(observed.IGW) && isPresentID(observed.VPC)),
		types.StepAWSCreateSubnetsPublic: !expectedSubnetsRequired(expected.Subnets.PublicRequired) ||
			len(observed.PublicSubnets) >= expected.Subnets.PublicRequired,
		types.StepAWSCreateSubnetsPrivate: !expectedSubnetsRequired(expected.Subnets.PrivateRequired) ||
			len(observed.PrivateSubnets) >= expected.Subnets.PrivateRequired,
		types.StepAWSCreateRouteTablesPublic: !expected.RouteTables.PublicRequired ||
			observed.PublicRoutingReady,
		types.StepAWSAttachIGWRoutesPublic: !expected.RouteTables.PublicRequired ||
			observed.PublicRoutingReady,
		types.StepAWSAssociateRoutesPublic: !expected.RouteTables.PublicRequired ||
			observed.PublicRoutingReady,
		types.StepAWSCreateSecurityGroups: (!expected.SecurityGroups.EdgeRequired || isPresentID(observed.EdgeSecurityGroup)) &&
			(!expected.SecurityGroups.BaseRequired || isPresentID(observed.BaseSecurityGroup)),
		types.StepAWSCreateNATEIP: !expected.NAT.Required ||
			allPresentIDs(observed.NATEIPs, expected.NAT.GatewayCount),
		types.StepAWSCreateNATGateway: !expected.NAT.Required ||
			(allPresentIDs(observed.NATGateways, expected.NAT.GatewayCount) &&
				allPresentIDs(observed.NATEIPs, expected.NAT.GatewayCount)),
		types.StepAWSCreateRouteTablesPrivate: !expected.RouteTables.PrivateRequired ||
			allPresentIDs(observed.PrivateRouteTables, expected.NAT.PrivateRTCount),
		types.StepAWSAttachNATRoutesPrivate: !expected.RouteTables.PrivateRequired ||
			(allPresentIDs(observed.PrivateRouteTables, expected.NAT.PrivateRTCount) &&
				allPresentIDs(observed.NATGateways, expected.NAT.GatewayCount)),
		types.StepAWSAssociateRoutesPrivate: privateAssociationsReady,
		types.StepAWSCreateALB:              !expected.ALB.Required || isPresentARN(observed.ALB),
		types.StepAWSCreateTargetGroup:      !expected.TargetGroup.Required || isPresentARN(observed.TargetGroup),
		types.StepAWSCreateListenerHTTP: !expected.ListenerHTTP.Required ||
			isPresentARN(observed.HTTPListener),
		types.StepAWSReconcileEdgeWAF:                    edgeWAFReconcileReady(expected, observed),
		types.StepAWSCreateListenerHTTPS:                 false,
		types.StepAWSConfigureListenerRules:              false,
		types.StepAWSDeleteListenerHTTPS:                 !isPresentARN(observed.HTTPSListener),
		types.StepAWSDeleteListenerHTTP:                  !isPresentARN(observed.HTTPListener),
		types.StepAWSDeleteEdgeWAF:                       edgeWAFDeleteReady(observed),
		types.StepAWSDeleteTargetGroup:                   !isPresentARN(observed.TargetGroup),
		types.StepAWSDeleteALB:                           !isPresentARN(observed.ALB),
		types.StepAWSDeleteRouteTableAssociationsPrivate: len(observed.PrivateRouteTables) == 0,
		types.StepAWSDeleteNATGateway:                    len(observed.NATGateways) == 0,
		types.StepAWSReleaseNATEIP:                       len(observed.NATEIPs) == 0,
		types.StepAWSDeleteSecurityGroups:                securityGroupsDeleteReady(observed, foundationDeleting),
		types.StepAWSDeleteRouteTableAssociations:        !isPresentID(observed.PublicRouteTable),
		types.StepAWSDeleteRouteTablesPublic:             !isPresentID(observed.PublicRouteTable),
		types.StepAWSDeleteRouteTablesPrivate:            len(observed.PrivateRouteTables) == 0,
		types.StepAWSDeleteSubnetsPublic:                 len(observed.PublicSubnets) == 0,
		types.StepAWSDeleteSubnetsPrivate:                len(observed.PrivateSubnets) == 0,
		types.StepAWSDetachDeleteIGW:                     internetGatewayDeleteReady(observed, foundationDeleting),
		types.StepAWSDeleteVPC:                           !isPresentID(observed.VPC),
	}

	deployCompleteKeys := []string{
		types.StepAWSCreateVPC,
		types.StepAWSCreateIGW,
		types.StepAWSCreateSubnetsPublic,
		types.StepAWSCreateRouteTablesPublic,
		types.StepAWSAttachIGWRoutesPublic,
		types.StepAWSAssociateRoutesPublic,
	}
	if expected.NAT.Required {
		deployCompleteKeys = append(deployCompleteKeys,
			types.StepAWSCreateSecurityGroups,
			types.StepAWSCreateNATEIP,
			types.StepAWSCreateNATGateway,
			types.StepAWSCreateRouteTablesPrivate,
			types.StepAWSAttachNATRoutesPrivate,
			types.StepAWSAssociateRoutesPrivate,
			types.StepAWSCreateALB,
			types.StepAWSCreateListenerHTTP,
		)
		if expected.WAF.Required {
			deployCompleteKeys = append(deployCompleteKeys, types.StepAWSReconcileEdgeWAF)
		}
	} else if expected.SecurityGroups.EdgeRequired {
		deployCompleteKeys = append(deployCompleteKeys,
			types.StepAWSCreateSecurityGroups,
			types.StepAWSCreateALB,
			types.StepAWSCreateTargetGroup,
			types.StepAWSCreateListenerHTTP,
		)
	}
	readiness[types.StepAWSDeployComplete] = allReady(readiness, deployCompleteKeys)

	deleteCompleteKeys := []string{
		types.StepAWSDeleteListenerHTTP,
		types.StepAWSDeleteEdgeWAF,
		types.StepAWSDeleteTargetGroup,
		types.StepAWSDeleteALB,
		types.StepAWSDeleteRouteTableAssociationsPrivate,
		types.StepAWSDeleteNATGateway,
		types.StepAWSReleaseNATEIP,
		types.StepAWSDeleteRouteTablesPrivate,
		types.StepAWSDeleteSecurityGroups,
		types.StepAWSDeleteRouteTablesPublic,
		types.StepAWSDeleteSubnetsPrivate,
		types.StepAWSDeleteSubnetsPublic,
		types.StepAWSDetachDeleteIGW,
		types.StepAWSDeleteVPC,
	}
	readiness[types.StepAWSDeleteComplete] = allReady(readiness, deleteCompleteKeys)

	return readiness
}

func internetGatewayDeleteReady(observed ObservedNetworkState, foundationDeleting bool) bool {
	if foundationDeleting {
		return len(observed.ManagedInternetGateways) == 0
	}
	return !isPresentID(observed.IGW)
}

func securityGroupsDeleteReady(observed ObservedNetworkState, foundationDeleting bool) bool {
	if foundationDeleting {
		return len(observed.ManagedSecurityGroups) == 0
	}
	return !isPresentID(observed.EdgeSecurityGroup) && !isPresentID(observed.BaseSecurityGroup)
}

func allReady(readiness map[string]bool, keys []string) bool {
	for _, key := range keys {
		if !readiness[key] {
			return false
		}
	}
	return true
}

func isPresentID(res state.AWSDeployResource) bool {
	return res.ID != ""
}

func isPresentARN(res state.AWSDeployResource) bool {
	return res.ARN != ""
}

func isPresentName(res state.AWSDeployResource) bool {
	return res.Name != ""
}

func expectedSubnetsRequired(count int) bool {
	return count > 0
}

func edgeWAFReconcileReady(expected ExpectedTopology, observed ObservedNetworkState) bool {
	if !expected.WAF.Required {
		return !observed.EdgeWAFManagedAssociated && !isPresentARN(observed.EdgeWAF)
	}
	if !observed.EdgeWAFManagedAssociated || !isPresentARN(observed.EdgeWAF) {
		return false
	}
	return observed.EdgeWAFRateLimitPerFiveMin == expected.WAF.RateLimitPerFiveMin && observed.EdgeWAFChatBodySizePolicy == expected.WAF.ChatBodySizePolicy
}

func edgeWAFDeleteReady(observed ObservedNetworkState) bool {
	return !observed.EdgeWAFManagedAssociated && !isPresentARN(observed.EdgeWAF)
}
