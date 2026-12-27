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
	"lvx-deploy/internal/statejournal"
	"lvx-deploy/internal/types/state"
)

// finalizeCreateCompleteJournal compacts j after a successful non-delete operation
// reaches its deploy-complete step and the owning component is settled.
func finalizeCreateCompleteJournal(
	j *state.AWSDeployJournal,
	componentStatus string,
	operation state.Operation,
	completeStepKey string,
	eventStepKey string,
	eventStatus state.Status,
) *state.AWSDeployJournal {
	if operation == state.OperationDelete {
		return j
	}
	if eventStatus != state.StatusSuccess || eventStepKey != completeStepKey {
		return j
	}
	if !statejournal.ShouldCompact(j, componentStatus) {
		return j
	}
	return statejournal.Compact(j)
}

// finalizeDeleteCompleteJournal compacts j after a successful delete operation
// reaches its delete-complete step. Pass componentStatus as "" - delete-complete
// compaction must not be blocked by DELETING.
func finalizeDeleteCompleteJournal(
	j *state.AWSDeployJournal,
	operation state.Operation,
	deleteCompleteStepKey string,
	eventStepKey string,
	eventStatus state.Status,
) *state.AWSDeployJournal {
	if operation != state.OperationDelete {
		return j
	}
	if eventStatus != state.StatusSuccess || eventStepKey != deleteCompleteStepKey {
		return j
	}
	if !statejournal.ShouldCompact(j, "") {
		return j
	}
	return statejournal.Compact(j)
}
