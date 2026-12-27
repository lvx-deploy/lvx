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

import "lvx-deploy/internal/types/common"

// StagingCancelSelection selects staging/build work to cancel immediately in the cloud.
type StagingCancelSelection struct {
	All      bool
	ModelIDs []string
	ImageIDs []string
}

// StagingCancelOutcomeKind identifies the asset kind for a cancel outcome.
type StagingCancelOutcomeKind string

const (
	StagingCancelOutcomeCancelled StagingCancelOutcomeKind = "cancelled"
	StagingCancelOutcomeSkipped   StagingCancelOutcomeKind = "skipped"
	StagingCancelOutcomeError     StagingCancelOutcomeKind = "error"
)

// StagingCancelOutcome reports the result of cancelling one asset's staging/build job.
type StagingCancelOutcome struct {
	Kind    common.ComponentKind
	AssetID string
	Result  StagingCancelOutcomeKind
	Message string
}

// StagingCancelResult aggregates cancel outcomes across one or more assets.
type StagingCancelResult struct {
	All                 bool
	Outcomes            []StagingCancelOutcome
	TerminatedInstances []string
	Notes               []string
}

// HasErrors reports whether any outcome failed with an error.
func (r *StagingCancelResult) HasErrors() bool {
	if r == nil {
		return false
	}
	for _, o := range r.Outcomes {
		if o.Result == StagingCancelOutcomeError {
			return true
		}
	}
	return false
}
