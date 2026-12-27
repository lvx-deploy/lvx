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
	"strings"

	"lvx-deploy/internal/clioutput"
	"lvx-deploy/internal/repository"
	"lvx-deploy/internal/types"
)

// DeployAWSHeaderEntries builds provider/region/account entries for the deploy command header.
func DeployAWSHeaderEntries(project, stateProject *types.Project) []clioutput.HeaderEntry {
	if project == nil || project.Provider.AWS == nil {
		return nil
	}
	entries := []clioutput.HeaderEntry{{Key: "Provider", Value: "AWS"}}
	if region := strings.TrimSpace(project.Provider.AWS.Region); region != "" {
		entries = append(entries, clioutput.HeaderEntry{Key: "Region", Value: region})
	}
	if stateProject != nil && stateProject.StateProvider.AWS != nil {
		if accountID := strings.TrimSpace(stateProject.StateProvider.AWS.AccountID); accountID != "" {
			entries = append(entries, clioutput.HeaderEntry{Key: "Account", Value: accountID})
		}
	}
	return entries
}

func (o *Orchestrator) printDeployCommandHeader(dryRun bool) {
	if o == nil || o.renderer == nil {
		return
	}
	// lvx deploy prints plan (product header + context) before execution; skip duplicate chrome.
	if o.DocumentHeaderContinued {
		return
	}
	observed := repository.RuntimeFromState(*o.StateProject)
	entries := DeployAWSHeaderEntries(o.Project, &observed)
	if dryRun {
		entries = append(entries, clioutput.HeaderEntry{Key: "Mode", Value: "Dry run"})
	}
	name, id := "", ""
	if o.Project != nil {
		name, id = o.Project.Name, o.Project.ID
	}
	o.renderer.PrintCommandHeader(name, id, entries)
}
