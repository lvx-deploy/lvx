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

package deploy

import (
	"slices"

	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/state"
)

func networkProviderSnapshot(network types.Network) types.Network {
	network.Meta.UpdatedAt = copyValue(network.Meta.UpdatedAt)
	if network.State.AWS == nil {
		return network
	}
	aws := *network.State.AWS
	aws.Foundation.AvailabilityZones = slices.Clone(aws.Foundation.AvailabilityZones)
	aws.Foundation.Subnets = slices.Clone(aws.Foundation.Subnets)
	aws.Foundation.RouteTables = slices.Clone(aws.Foundation.RouteTables)
	aws.DeployJournal = cloneDeployJournal(aws.DeployJournal)
	if aws.Edge != nil {
		edge := *aws.Edge
		edge.LoadBalancer = copyValue(edge.LoadBalancer)
		edge.Listeners = slices.Clone(edge.Listeners)
		edge.Certificates = slices.Clone(edge.Certificates)
		edge.WAF = copyValue(edge.WAF)
		aws.Edge = &edge
	}
	network.State.AWS = &aws
	return network
}

// cloneInputNetwork protects the caller's state while merge backfills network
// handles from the journal. The resulting network remains mutable within the
// deployment session until network transitions move behind the workspace.
func cloneInputNetwork(network state.Network) state.Network {
	if network.AWS == nil {
		return network
	}
	aws := *network.AWS
	aws.Foundation.AvailabilityZones = slices.Clone(aws.Foundation.AvailabilityZones)
	aws.Foundation.Subnets = slices.Clone(aws.Foundation.Subnets)
	aws.Foundation.RouteTables = slices.Clone(aws.Foundation.RouteTables)
	aws.Edge.SecurityGroups = copyValue(aws.Edge.SecurityGroups)
	aws.Edge.LoadBalancer = copyValue(aws.Edge.LoadBalancer)
	aws.Edge.Listeners = slices.Clone(aws.Edge.Listeners)
	aws.Edge.Certificates = slices.Clone(aws.Edge.Certificates)
	aws.Edge.WAF = copyValue(aws.Edge.WAF)
	aws.DeployJournal = cloneDeployJournal(aws.DeployJournal)
	network.AWS = &aws
	return network
}
