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

package snapshot

import (
	"lvx-deploy/internal/network"
	"lvx-deploy/internal/planner"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
	plantypes "lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

func FoundationZoneExpansionRepair(op planner.Operation, diff *planner.DiffResult) bool {
	target, ok := op.Component.(*types.Network)
	if !ok || diff == nil || diff.State == nil || diff.State.Network == nil {
		return false
	}
	return network.FoundationZoneExpansionDesiredRuntime(target, diff.State.Network)
}

func NetworkStepDone(key string, planNetwork *types.Network, stateNetwork *types.Network) bool {
	return allNetworkStepsDone([]string{key}, planNetwork, stateNetwork)
}

func allNetworkStepsDone(keys []string, planNetwork *types.Network, stateNetwork *types.Network) bool {
	if stateNetwork == nil {
		return false
	}
	journalRes := func(key string) state.AWSDeployResource {
		if stateNetwork.State.AWSDeployJournal() == nil {
			return state.AWSDeployResource{}
		}
		return stateNetwork.State.AWSDeployJournal().Resources[key]
	}
	for _, key := range keys {
		done := false
		switch key {
		case types.StepAWSCreateVPC:
			done = stateNetwork.State.AWS != nil && stateNetwork.State.AWS.Foundation.VPC.ID != ""
		case types.StepAWSCreateIGW:
			done = foundationIGWReady(stateNetwork) || journalRes(types.ResourceKeyIGW).ID != ""
		case types.StepAWSCreateSubnetsPublic:
			done = foundationPublicSubnetCount(stateNetwork) >= plannedFoundationZoneCount(planNetwork)
		case types.StepAWSCreateRouteTablesPublic:
			done = foundationPublicRouteTableReady(stateNetwork) || journalRes(types.ResourceKeyRouteTable).ID != ""
		case types.StepAWSAttachIGWRoutesPublic, types.StepAWSAssociateRoutesPublic:
			done = foundationPublicRoutingStepsDone(planNetwork, stateNetwork)
		case types.StepAWSCreateSecurityGroups:
			done = journalRes(types.ResourceKeySecGroupALB).ID != "" &&
				journalRes(types.ResourceKeySecGroupBase).ID != ""
		case types.StepAWSCreateNATEIP:
			done = allIndexedNetworkJournalIDsDone(stateNetwork, planNetwork, types.ResourceKeyNATEIPAt)
		case types.StepAWSCreateNATGateway:
			done = allIndexedNetworkJournalIDsDone(stateNetwork, planNetwork, types.ResourceKeyNATGatewayAt)
		case types.StepAWSCreateRouteTablesPrivate, types.StepAWSAttachNATRoutesPrivate:
			done = allIndexedNetworkJournalIDsDone(stateNetwork, planNetwork, types.ResourceKeyRouteTablePrivateAt)
		case types.StepAWSAssociateRoutesPrivate:
			done = allIndexedNetworkJournalIDsDone(stateNetwork, planNetwork, types.ResourceKeyRouteTablePrivateAt) &&
				stateNetwork.State.AWS != nil && hasPrivateSubnets(stateNetwork.State.AWS.Foundation.Subnets)
		case types.StepAWSCreateStagingBucket:
			done = false
		case types.StepAWSCreateALB:
			done = journalRes(types.ResourceKeyALB).ARN != ""
		case types.StepAWSCreateTargetGroup:
			done = journalRes(types.ResourceKeyTargetGroup).ARN != "" || (planNetwork != nil && !planNetwork.Plan.EdgeDesired())
		case types.StepAWSCreateListenerHTTP:
			done = journalRes(types.ResourceKeyListenerHTTP).ARN != ""
		}
		if !done {
			return false
		}
	}
	return true
}

func expectedNATResourceCount(planNetwork *types.Network) int {
	if planNetwork == nil {
		return 1
	}
	zones := planNetwork.Plan.FoundationZoneCount()
	if zones < 1 {
		zones = plantypes.DefaultNetworkZoneCount
	}
	return common.NATGatewayCount(planNetwork.Plan.NATMode(), zones)
}

func allIndexedNetworkJournalIDsDone(
	stateNetwork *types.Network,
	planNetwork *types.Network,
	at func(int) string,
) bool {
	if stateNetwork == nil {
		return false
	}
	count := expectedNATResourceCount(planNetwork)
	journalRes := func(key string) state.AWSDeployResource {
		if stateNetwork.State.AWSDeployJournal() == nil {
			return state.AWSDeployResource{}
		}
		return stateNetwork.State.AWSDeployJournal().Resources[key]
	}
	for i := 0; i < count; i++ {
		if journalRes(at(i)).ID == "" {
			return false
		}
	}
	return true
}

func hasPrivateSubnets(subnets []types.NetworkStateAWSSubnet) bool {
	for _, subnet := range subnets {
		if !subnet.Public {
			return true
		}
	}
	return false
}

func plannedFoundationZoneCount(planNetwork *types.Network) int {
	if planNetwork == nil {
		return plantypes.DefaultNetworkZoneCount
	}
	zones := planNetwork.Plan.FoundationZoneCount()
	if zones < 1 {
		return plantypes.DefaultNetworkZoneCount
	}
	return zones
}

func foundationPublicSubnetCount(stateNetwork *types.Network) int {
	if stateNetwork == nil || stateNetwork.State.AWS == nil {
		return 0
	}
	count := 0
	for _, sn := range stateNetwork.State.AWS.Foundation.Subnets {
		if sn.Public && sn.ID != "" {
			count++
		}
	}
	return count
}

func foundationIGWReady(stateNetwork *types.Network) bool {
	if stateNetwork == nil || stateNetwork.State.AWS == nil {
		return false
	}
	f := stateNetwork.State.AWS.Foundation
	if f.VPC.ID == "" {
		return false
	}
	return f.IGW.ID != ""
}

func foundationPublicRouteTableReady(stateNetwork *types.Network) bool {
	if stateNetwork == nil || stateNetwork.State.AWS == nil {
		return false
	}
	for _, rt := range stateNetwork.State.AWS.Foundation.RouteTables {
		if rt.Public && rt.ID != "" {
			return true
		}
	}
	return false
}

func foundationPublicRoutingStepsDone(planNetwork, stateNetwork *types.Network) bool {
	if foundationPublicSubnetCount(stateNetwork) < plannedFoundationZoneCount(planNetwork) {
		return false
	}
	return types.FoundationPublicRoutingReady(stateNetwork)
}
