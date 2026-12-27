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

package deploycommand

import (
	"fmt"

	"lvx-deploy/internal/clioutput"
	"lvx-deploy/internal/clioutput/styles"
	"lvx-deploy/internal/deploy/inflight"
)

// FormatDeploySessionBlockedDocument renders the blocked-session guard when new plan intent conflicts with in-flight work.
func FormatDeploySessionBlockedDocument(sty *styles.Styles, inFlight inflight.Report) string {
	doc := clioutput.NewDocument(sty)
	doc.LeadStatus(clioutput.CheckboxWarn, "Deployment already in progress")
	doc.EnsureGap()
	for _, line := range inFlight.InProgressLines() {
		doc.AppendLine("  " + line)
	}
	doc.EnsureGap()
	doc.AppendLine("Finish or cancel in-flight work, then run `lvx deploy` again for new plan changes.")
	doc.EnsureGap()
	if inFlight.ImageBuildsLackWorkers() {
		doc.AppendLine("No worker is running for these image builds.")
		doc.AppendLine("Run `lvx staging cancel --image …` to mark them cancelled, then `lvx deploy` again.")
	} else {
		doc.AppendLine("Use `lvx plan` to review queued changes; `lvx staging cancel` to stop workers.")
	}
	doc.AppendLine("`--yes` does not bypass this guard.")
	return doc.String()
}

func writeDeploySessionBlocked(presenter *clioutput.ConsolePresenter, inFlight inflight.Report) error {
	return presenter.Block(FormatDeploySessionBlockedDocument(presenter.Styles(), inFlight))
}

func deploySessionBlockedError() error {
	return fmt.Errorf("deployment blocked while other work is in progress")
}
