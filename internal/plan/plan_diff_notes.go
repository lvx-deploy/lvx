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
	"fmt"

	"lvx-deploy/internal/clioutput"
)

func (f *Formatter) planDiffPartialCoverageNotes() []string {
	if !f.entryDiffsEnabled || !f.hasPendingOperations() {
		return nil
	}
	var notes []string
	if grouped := f.planDiffModelStagingGroupedBlockCount(); grouped >= 2 {
		msg := clioutput.DefaultMessageRegistry.Get(clioutput.InfoPlanDiffModelStagingGrouped)
		notes = append(notes, fmt.Sprintf(msg.Details, grouped))
	}
	blockCount := len(f.planDiffBlocks())
	if blockCount == 0 {
		return notes
	}
	pending := f.pendingOperationCount()
	if blockCount >= pending || !f.verbose {
		return notes
	}
	msg := clioutput.DefaultMessageRegistry.Get(clioutput.InfoPlanDiffPartialCoverage)
	notes = append(notes, fmt.Sprintf(msg.Details, pending, blockCount))
	return notes
}
