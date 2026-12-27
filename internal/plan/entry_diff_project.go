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
	"lvx-deploy/internal/planpreview"
	"lvx-deploy/internal/repository"
	"lvx-deploy/internal/types/common"
)

func entryDiffForProject(op planner.Operation, ctx EntryDiffContext) (before, after any, ok bool) {
	if ctx.Diff == nil || ctx.Diff.Plan == nil || op.Action != common.ActionDelete {
		return nil, nil, false
	}
	if op.ComponentID != planner.ProjectComponentID {
		return nil, nil, false
	}
	planProj := repository.PlanFromRuntime(*ctx.Diff.Plan)
	beforeEntry := planpreview.ProjectShellEntryFrom(planProj)
	beforeEntry.OnDeploy = ""
	return beforeEntry, nil, true
}
