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

package service

import (
	"context"
	"fmt"
	"time"

	deploymeta "lvx-deploy/internal/deploy/deployment"
	"lvx-deploy/internal/types/common"
)

// ScanStaleJournalResources compares persisted service journal breadcrumbs against
// live AWS after deploy reconcile logic. Does not write state.
func (d *Deployer) ScanStaleJournalResources(ctx context.Context) ([]deploymeta.StaleJournalEntry, error) {
	before := deploymeta.CopyJournalResources(d.service.State.DeployJournal)
	if len(before) == 0 {
		return nil, nil
	}

	d.hydrateServiceStateFromJournal(d.service.State)
	if err := d.discoverServiceResources(ctx); err != nil {
		return nil, fmt.Errorf("failed to discover service resources: %w", err)
	}
	if err := d.reconcileServiceStateAgainstAWS(ctx); err != nil {
		return nil, err
	}

	after := deploymeta.MapServiceJournalResources(d.buildDeploymentSnapshot(time.Now().UTC().Format(time.RFC3339)))
	return deploymeta.DiffStaleJournal(
		before,
		after,
		string(common.ComponentKindService),
		d.service.ID,
		d.service.DisplayName(),
	), nil
}
