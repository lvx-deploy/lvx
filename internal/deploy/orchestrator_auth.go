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
	"context"
	"fmt"
	"time"

	"lvx-deploy/internal/authmanifest"
	"lvx-deploy/internal/clioutput"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/state"
)

// AuthSidecarReloader is optionally implemented by cloud providers that can
// signal lvx-auth on running service instances after auth manifest sync.
type AuthSidecarReloader interface {
	ReloadServiceAuthSidecars(ctx context.Context, serviceIDs []string) error
}

// AuthRevisionWaiter confirms that all current service instances have loaded
// the exact policy revision. Failure or uncertainty must prevent the switch.
type AuthRevisionWaiter interface {
	WaitForServiceAuthRevision(context.Context, string, string, int64) error
}

func (o *Orchestrator) needsPreServiceAuthManifestSync(authSyncAfterDeletes bool) bool {
	if o == nil || o.ExecutionPlan == nil {
		return false
	}
	return NeedsPreServiceAuthManifestSync(o.ExecutionPlan.Diff, o.Project, authSyncAfterDeletes)
}

// syncAuthManifests builds per-service auth allowlists from the merged project and
// writes them to the project staging bucket. Called before service create/update
// (so lvx-auth can start with an empty endpoints list) and again after
// endpoint/key changes. No-op when the bucket is unset or there are no services.
func (o *Orchestrator) syncAuthManifests(ctx context.Context) error {
	if o == nil || o.Project == nil || o.StateProject == nil {
		return nil
	}
	if o.StateProject.Provider.AWS == nil {
		return nil
	}
	bucket := o.StateProject.Provider.AWS.Storage.BucketName
	if bucket == "" {
		return nil
	}

	provider := o.Providers[common.ProviderAWS]

	manifests := BuildServiceAuthManifests(*o.Project, time.Now().UTC())
	if len(manifests) == 0 {
		return nil
	}
	authProvider, err := requireCapability[AuthManifestProvider](provider, "service auth manifests")
	if err != nil {
		return err
	}
	o.ensureAuthManifestRevisionsAdvance(manifests)

	o.renderer.OnAuthManifestSync(len(manifests))
	if err := authProvider.SyncServiceAuthManifests(ctx, bucket, manifests); err != nil {
		return fmt.Errorf("failed to sync service auth manifests: %w", err)
	}
	o.recordAuthManifestReconciliation(manifests)
	if err := o.persistStateOnFailure(); err != nil {
		return fmt.Errorf("failed to persist service auth manifest reconciliation: %w", err)
	}
	o.renderer.OnAuthManifestSyncComplete()

	if reloader, ok := provider.(AuthSidecarReloader); ok {
		ids := make([]string, 0, len(manifests))
		for id := range manifests {
			ids = append(ids, id)
		}
		if err := reloader.ReloadServiceAuthSidecars(ctx, ids); err != nil {
			// Best-effort: poll remains the backup path.
			clioutput.WarnNotice(ctx, "auth sidecar reload signal failed (sidecar will poll within ~30s): %v", err)
		}
	}
	return nil
}

func (o *Orchestrator) ensureAuthManifestRevisionsAdvance(manifests map[string]common.ServiceAuthManifest) {
	for serviceID, manifest := range manifests {
		service := findObservedRuntimeService(o.StateProject.Services, serviceID)
		if service == nil || service.State.ReconciledAuthManifest == nil {
			continue
		}
		if manifest.Revision <= service.State.ReconciledAuthManifest.Revision {
			manifest.Revision = service.State.ReconciledAuthManifest.Revision + 1
			manifests[serviceID] = manifest
		}
	}
}

func (o *Orchestrator) authManifestsNeedReconciliation() bool {
	if o == nil || o.Project == nil || o.StateProject == nil {
		return false
	}
	manifests := authmanifest.Build(*o.Project, time.Unix(0, 0).UTC())
	for serviceID, manifest := range manifests {
		service := findObservedRuntimeService(o.StateProject.Services, serviceID)
		if service == nil || !service.State.ReconciledAuthManifest.Matches(authmanifest.Fingerprint(manifest)) {
			return true
		}
	}
	return false
}

func (o *Orchestrator) recordAuthManifestReconciliation(manifests map[string]common.ServiceAuthManifest) {
	for serviceID, manifest := range manifests {
		reconciled := &state.ServiceReconciledAuthManifest{
			Fingerprint: authmanifest.Fingerprint(manifest),
			Revision:    manifest.Revision,
		}
		planned := findRuntimeService(o.Project.Services, serviceID)
		observed := findObservedRuntimeService(o.StateProject.Services, serviceID)
		if planned != nil {
			planned.State.ReconciledAuthManifest = reconciled
		}
		if observed != nil {
			current := *observed
			current.State.ReconciledAuthManifest = reconciled
			o.storeObservedService(current)
		} else if planned != nil && planned.ID != "" {
			o.storeObservedService(*planned)
		}
	}
}

func findRuntimeService(services []types.Service, serviceID string) *types.Service {
	for i := range services {
		if services[i].ID == serviceID {
			return &services[i]
		}
	}
	return nil
}
