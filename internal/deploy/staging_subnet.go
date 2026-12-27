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
	"fmt"

	"lvx-deploy/internal/types"
)

func stagingPublicSubnetPrecheck(network *types.Network) error {
	if network == nil {
		return fmt.Errorf("network foundation must complete before staging workers can launch")
	}
	if !types.FoundationPublicRoutingReady(network) {
		return fmt.Errorf("network foundation public routing is not ready; run `lvx deploy` to repair foundation before launching staging workers")
	}
	if network.State.Status != types.NetworkStatusFoundationReady &&
		network.State.Status != types.NetworkStatusReady {
		return fmt.Errorf("network foundation must complete before staging workers can launch (current status: %s)", network.State.Status)
	}
	return nil
}

// StagingPublicSubnetIDsFromNetwork returns all LVX-managed public subnet IDs in
// foundation state order (deduplicated). Network foundation must be ready.
func StagingPublicSubnetIDsFromNetwork(network *types.Network) ([]string, error) {
	if err := stagingPublicSubnetPrecheck(network); err != nil {
		return nil, err
	}
	if network.State.AWS == nil {
		return nil, fmt.Errorf("no public subnet found in LVX Deploy network state - ensure network foundation completed successfully")
	}
	seen := make(map[string]struct{})
	var ids []string
	for _, sn := range network.State.AWS.Foundation.Subnets {
		if !sn.Public || sn.ID == "" {
			continue
		}
		if _, ok := seen[sn.ID]; ok {
			continue
		}
		seen[sn.ID] = struct{}{}
		ids = append(ids, sn.ID)
	}
	if len(ids) == 0 {
		return nil, fmt.Errorf("no public subnet found in LVX Deploy network state - ensure network foundation completed successfully")
	}
	return ids, nil
}

// StagingSubnetFromNetwork returns the first public subnet ID from the LVX-managed
// network state. Network foundation must complete before staging workers can launch.
func StagingSubnetFromNetwork(network *types.Network) (string, error) {
	ids, err := StagingPublicSubnetIDsFromNetwork(network)
	if err != nil {
		return "", err
	}
	return ids[0], nil
}
