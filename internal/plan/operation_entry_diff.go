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
	"strings"

	"lvx-deploy/internal/clioutput"
	"lvx-deploy/internal/planentry"
	"lvx-deploy/internal/planner"
	"lvx-deploy/internal/types/common"
)

func (f *Formatter) operationEntryDiffYAML(op planner.Operation) string {
	if !f.entryDiffsEnabled || f.diff == nil {
		return ""
	}
	before, after, ok := EntryDiffForOperation(op, EntryDiffContext{Diff: f.diff})
	if !ok {
		return ""
	}
	before = projectEntryForPlanDiff(op, before)
	after = projectEntryForPlanDiff(op, after)
	var opts []clioutput.PlanEntryDiffOption
	// Token refresh only changes on_deploy. Durable plan diffs hide that field, which
	// would drop the credential block when the username is unchanged.
	if !credentialTokenRefresh(op) {
		opts = append(opts, clioutput.WithDurablePlanFileShape())
	}
	if f.diff.Plan != nil {
		opts = append(opts, clioutput.WithServiceIDLabel(planentry.ServiceIDLabelFunc(f.diff.Plan.Services)))
	}
	formatted, err := clioutput.FormatPlanEntryChange(f.sty, before, after, opts...)
	if err != nil || !clioutput.DiffHasChanges(formatted) {
		return ""
	}
	return strings.TrimSuffix(formatted, "\n")
}

func credentialTokenRefresh(op planner.Operation) bool {
	return op.ComponentType == common.ComponentKindCredentials && op.Action == common.ActionUpdate
}
