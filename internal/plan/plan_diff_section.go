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

	"lvx-deploy/internal/planner"
)

// formatPlanDiffSection renders YAML entry diffs for pending operations (Plan Diff document section).
func (f *Formatter) formatPlanDiffSection() string {
	return strings.Join(f.planDiffBlocks(), "\n\n")
}

func (f *Formatter) planDiffBlocks() []string {
	if !f.entryDiffsEnabled {
		return nil
	}
	var blocks []string
	for _, op := range f.executionOperations() {
		if block := f.formatPlanDiffBlock(op); block != "" {
			blocks = append(blocks, block)
		}
	}
	return f.appendDeferredProjectDeletePlanDiff(blocks)
}

func (f *Formatter) formatPlanDiffBlock(op planner.Operation) string {
	yamlBody := f.operationEntryDiffYAML(op)
	if yamlBody == "" {
		return ""
	}
	label := planOpIndent + planDiffHeading(op, f.diff)
	diff := indentPlanEntryDiffBlock(planOpIndent, yamlBody)
	return label + "\n\n" + diff
}
