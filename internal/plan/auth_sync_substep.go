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

package plan

import (
	"lvx-deploy/internal/planner"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
)

const authSyncSubstepDisplay = "Write service auth manifest to S3"

// AuthManifestSyncPlanned reports whether deploy would run syncAuthManifests with
// at least one service manifest (mirrors deploy.BuildServiceAuthManifests + bucket gate).
func AuthManifestSyncPlanned(opts SubstepsOptions) bool {
	if opts.Diff == nil || opts.Diff.Plan == nil {
		return false
	}
	if projectStorageBucket(opts.Diff) == "" {
		return false
	}
	return anyNonDeleteService(opts.Diff.Plan)
}

func projectStorageBucket(diff *planner.DiffResult) string {
	if diff.State == nil || diff.State.StateProvider.AWS == nil {
		return ""
	}
	return diff.State.StateProvider.AWS.Storage.BucketName
}

func anyNonDeleteService(project *types.Project) bool {
	for _, srv := range project.Services {
		if srv.ID == "" {
			continue
		}
		if srv.OnDeploy != common.ActionDelete {
			return true
		}
	}
	return false
}

func appendAuthSyncSubstepIfNeeded(substeps []OperationSubstep, opts SubstepsOptions) []OperationSubstep {
	if !AuthManifestSyncPlanned(opts) {
		return substeps
	}
	return append(substeps, OperationSubstep{Display: authSyncSubstepDisplay})
}
