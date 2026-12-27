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
	"strings"

	"lvx-deploy/internal/clioutput"
	"lvx-deploy/internal/clioutput/styles"
	"lvx-deploy/internal/deploy"
	"lvx-deploy/internal/deploy/inflight"
	"lvx-deploy/internal/types"
)

const deployResumeSessionTitle = "Resuming In-flight Deployment Watch"

// FormatDeployResumeDocument renders the compact command header, deploy session title (h1), and in-flight list.
func FormatDeployResumeDocument(sty *styles.Styles, projectName, projectID string, entries []clioutput.HeaderEntry, inFlight inflight.Report) string {
	doc := clioutput.NewDocument(sty)
	doc.CommandHeader(clioutput.RenderCommandHeaderCompact(sty, "", projectName, projectID, entries))
	doc.AppendLine("")
	session := strings.TrimSuffix(clioutput.FormatDeploySessionTitle(sty, deployResumeSessionTitle), "\n\n")
	for _, line := range strings.Split(session, "\n") {
		doc.AppendLine(line)
	}
	doc.AppendLine("")
	for _, line := range inFlight.InProgressLines() {
		doc.AppendLine("  " + line)
	}
	if len(inFlight.InProgressLines()) > 0 {
		doc.AppendLine("")
	}
	return doc.String()
}

func writeDeployResumeHeader(presenter *clioutput.ConsolePresenter, project, stateProject *types.Project, inFlight inflight.Report) error {
	name, id := "", ""
	if project != nil {
		name, id = project.Name, project.ID
	}
	entries := deploy.DeployAWSHeaderEntries(project, stateProject)
	doc := FormatDeployResumeDocument(presenter.Styles(), name, id, entries, inFlight)
	return presenter.Block(doc)
}

func writeDeployResumeStillInProgress(presenter *clioutput.ConsolePresenter) error {
	sty := presenter.Styles()
	line := clioutput.StatusLine(sty, clioutput.CheckboxInfo, "Work is still in progress - run `lvx deploy` again to continue watching.")
	return presenter.Block(line)
}
