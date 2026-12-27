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
	"time"

	"lvx-deploy/internal/planner"
	"lvx-deploy/internal/servicescaling"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/state"
)

// NeedsPreServiceAuthManifestSync reports whether deploy should run syncAuthManifests
// before service create/update. Skips when every service UPDATE is an ACTIVE scaling change
// that does not alter the manifest (auth policy, usage logging opt-in); the manifest
// already in S3 is sufficient.
func NeedsPreServiceAuthManifestSync(diff *planner.DiffResult, project *types.Project, authSyncAfterDeletes bool) bool {
	if diff == nil || project == nil {
		return false
	}
	// The diff captures state before deployment. Storage runs before this
	// phase, so a bucket created in this plan is also available for sync.
	if !diff.ProjectStorage.NeedsBucket && projectAuthManifestBucket(diff) == "" {
		return false
	}
	if len(BuildServiceAuthManifests(*project, time.Now().UTC())) == 0 {
		return false
	}
	if authSyncAfterDeletes {
		return true
	}
	if len(diff.Services.ToCreate) > 0 {
		return true
	}
	if len(diff.Services.ToUpdate) == 0 {
		return false
	}
	return !allServiceUpdatesPreserveAuthManifest(project, diff.Services.ToUpdate)
}

func projectAuthManifestBucket(diff *planner.DiffResult) string {
	if diff.State == nil || diff.State.StateProvider.AWS == nil {
		return ""
	}
	return diff.State.StateProvider.AWS.Storage.BucketName
}

func allServiceUpdatesPreserveAuthManifest(project *types.Project, updates []types.Service) bool {
	for _, planSvc := range updates {
		svc := serviceForAuthSyncDecision(project, planSvc.ID)
		if svc == nil || !serviceUpdatePreservesAuthManifest(svc) {
			return false
		}
	}
	return true
}

func serviceForAuthSyncDecision(project *types.Project, id string) *types.Service {
	if project == nil || id == "" {
		return nil
	}
	for i := range project.Services {
		if project.Services[i].ID == id {
			return &project.Services[i]
		}
	}
	return nil
}

func serviceUpdatePreservesAuthManifest(svc *types.Service) bool {
	if svc == nil {
		return false
	}
	if svc.State.Status != state.ServiceStatusActive {
		return false
	}
	if !svc.State.ReconciledLogging.UsageEnabledMatches(svc.Plan.Logging) {
		return false
	}
	kind := servicescaling.ClassifyActiveUpdate(svc.State.Status, svc.State.ReconciledScaling, svc.Plan.Scaling)
	switch kind {
	case servicescaling.UpdateChangeNone,
		servicescaling.UpdateChangePolicyOnly,
		servicescaling.UpdateChangeNoBootstrap,
		servicescaling.UpdateChangeDownToZero,
		servicescaling.UpdateChangeUpFromZero,
		servicescaling.UpdateChangeUpWithBootstrap:
		return true
	default:
		return false
	}
}
