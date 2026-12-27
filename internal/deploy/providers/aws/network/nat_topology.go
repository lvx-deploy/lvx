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

	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/state"
)

func (d *Deployer) expectedNATGatewayCount() int {
	return common.NATGatewayCount(d.network.Plan.NATMode(), d.network.Plan.FoundationZoneCount())
}

func (d *Deployer) expectedPrivateRouteTableCount() int {
	return common.PrivateRouteTableCount(d.network.Plan.NATMode(), d.network.Plan.FoundationZoneCount())
}

func (d *Deployer) isPerAZNAT() bool {
	return d.network.Plan.NATMode() == common.NATModePerAZ
}

func hydrateIndexedNATFromJournal(res map[string]state.AWSDeployResource, state *NetworkDeploymentState) {
	state.NatEIPAllocationIds = readIndexedResourceIDs(res, types.ResourceKeyNATEIP)
	state.NatGatewayIds = readIndexedResourceIDs(res, types.ResourceKeyNATGateway)
	state.PrivateRouteTableIds = readIndexedResourceIDs(res, types.ResourceKeyRouteTablePrivate)
}

func readIndexedResourceIDs(res map[string]state.AWSDeployResource, prefix string) []string {
	if res == nil {
		return nil
	}
	ids := make([]string, 0)
	for i := 0; ; i++ {
		key := fmt.Sprintf("%s.%d", prefix, i)
		r, ok := res[key]
		if !ok {
			break
		}
		if r.ID != "" {
			ids = append(ids, r.ID)
		}
	}
	return ids
}

func readIndexedDeploymentIDs(resources map[string]string, prefix string) []string {
	if resources == nil {
		return nil
	}
	ids := make([]string, 0)
	for i := 0; ; i++ {
		key := fmt.Sprintf("%s.%d", prefix, i)
		id, ok := resources[key]
		if !ok {
			break
		}
		if id != "" {
			ids = append(ids, id)
		}
	}
	return ids
}

func countPresentIDs(resources []state.AWSDeployResource) int {
	n := 0
	for _, r := range resources {
		if r.ID != "" {
			n++
		}
	}
	return n
}

func allPresentIDs(resources []state.AWSDeployResource, required int) bool {
	if required <= 0 {
		return true
	}
	return countPresentIDs(resources) >= required
}

func (d *Deployer) needsNATTopologyReconcile(result *AuditResult) bool {
	if result == nil {
		return false
	}
	expectedGW := d.expectedNATGatewayCount()
	expectedRT := d.expectedPrivateRouteTableCount()
	if countPresentIDs(result.Observed.NATEIPs) > expectedGW {
		return true
	}
	if countPresentIDs(result.Observed.NATGateways) > expectedGW {
		return true
	}
	if countPresentIDs(result.Observed.PrivateRouteTables) > expectedRT {
		return true
	}
	return false
}
