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

package snapshot

import (
	"lvx-deploy/internal/planner"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/state"
)

func StepStatus(op planner.Operation, diff *planner.DiffResult, journal *state.AWSDeployJournal, key string, pendingOnly bool) state.Status {
	if journal != nil && len(journal.Steps) > 0 {
		step, exists := journal.Steps[key]
		if exists && step.Status == state.StatusFailed {
			return state.StatusFailed
		}
		if !pendingOnly && exists {
			if step.Status == state.StatusSuccess || step.Status == state.StatusSkipped {
				return state.StatusSuccess
			}
			return state.StatusPending
		}
	}
	if !pendingOnly && StepDone(op, key, diff, journal) {
		return state.StatusSuccess
	}
	return state.StatusPending
}
func JournalForComponent(diff *planner.DiffResult, kind common.ComponentKind, id string) *state.AWSDeployJournal {
	if diff == nil || diff.State == nil {
		return nil
	}
	switch kind {
	case common.ComponentKindNetwork:
		if diff.State.Network != nil {
			return diff.State.Network.State.AWSDeployJournal()
		}
	case common.ComponentKindService:
		for _, s := range diff.State.Services {
			if s.ID == id {
				return s.State.DeployJournal
			}
		}
	case common.ComponentKindEndpoint:
		for _, e := range diff.State.Endpoints {
			if e.ID == id && e.State.AWS != nil {
				return e.State.AWS.DeployJournal
			}
		}
	case common.ComponentKindKey:
		for _, k := range diff.State.Keys {
			if k.ID == id && k.State.AWS != nil {
				return k.State.AWS.DeployJournal
			}
		}
	case common.ComponentKindProject:
		if diff.State.StateProvider.AWS != nil {
			return diff.State.StateProvider.AWS.Storage.DeployJournal
		}
	case common.ComponentKindModel:
		for _, m := range diff.State.Assets.StateModels {
			if m.ID == id && m.AWS != nil {
				return m.AWS.DeployJournal
			}
		}
	case common.ComponentKindImage:
		for _, img := range diff.State.Assets.StateImages {
			if img.ID == id && img.AWS != nil {
				return img.AWS.DeployJournal
			}
		}
	}
	return nil
}
