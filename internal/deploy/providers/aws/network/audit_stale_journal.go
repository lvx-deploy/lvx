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

	"lvx-deploy/internal/deploy/deployment"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
)

// ScanStaleJournalResources compares persisted network journal breadcrumbs against
// live AWS after deploy reconcile logic. Does not write state.
func (d *Deployer) ScanStaleJournalResources(ctx context.Context) ([]deployment.StaleJournalEntry, error) {
	before := deployment.CopyJournalResources(d.network.State.AWSDeployJournal())
	if len(before) == 0 {
		return nil, nil
	}

	d.hydrateStateFromJournal(d.network.State.AWSDeployJournal())
	d.hydrateStateFromNetworkFoundation()
	if err := d.discoverAndMergeManagedResources(ctx); err != nil {
		return nil, fmt.Errorf("failed to discover network resources: %w", err)
	}
	if _, _, err := d.reconcileFoundationAgainstAWS(ctx); err != nil {
		return nil, fmt.Errorf("failed to reconcile network foundation: %w", err)
	}
	if err := d.reconcileEdgeAgainstAWS(ctx); err != nil {
		return nil, fmt.Errorf("failed to reconcile network edge: %w", err)
	}

	after := deployment.MapNetworkJournalResources(d.buildDeployment())
	return deployment.DiffStaleJournal(
		before,
		after,
		string(common.ComponentKindNetwork),
		d.provider.ProjectID(),
		networkDisplayName(d.network),
	), nil
}

func networkDisplayName(network types.Network) string {
	if network.Plan.Foundation.CIDR != "" {
		return network.Plan.Foundation.CIDR
	}
	return "network"
}
