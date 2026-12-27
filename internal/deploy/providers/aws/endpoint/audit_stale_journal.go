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

package endpoint

import (
	"context"
	"fmt"
	"time"

	deploymeta "lvx-deploy/internal/deploy/deployment"
	"lvx-deploy/internal/types/common"
)

// ScanStaleJournalResources compares persisted endpoint journal breadcrumbs against
// live AWS after deploy reconcile logic. Does not write state.
func (d *Deployer) ScanStaleJournalResources(ctx context.Context) ([]deploymeta.StaleJournalEntry, error) {
	before := deploymeta.CopyJournalResources(d.endpoint.State.AWS.DeployJournal)
	if len(before) == 0 {
		return nil, nil
	}

	d.hydrateEndpointStateFromJournal(d.endpoint.State)
	if err := d.discoverEndpointListenerRule(ctx); err != nil {
		return nil, fmt.Errorf("failed to discover endpoint listener rule: %w", err)
	}
	if err := d.reconcileEndpointStateAgainstAWS(ctx); err != nil {
		return nil, err
	}

	after := deploymeta.MapEndpointJournalResources(d.buildDeploymentSnapshot(time.Now().UTC().Format(time.RFC3339)))
	return deploymeta.DiffStaleJournal(
		before,
		after,
		string(common.ComponentKindEndpoint),
		d.endpoint.ID,
		d.endpoint.DisplayName(),
	), nil
}
