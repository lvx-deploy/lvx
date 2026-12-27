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

package clioutput

import (
	"strings"

	"lvx-deploy/internal/clioutput/styles"
	"lvx-deploy/internal/repository"
	plantypes "lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

// CommandHeaderFromProjects renders the compact command header from on-disk plan and state.
// Name, id, and region come from the plan. Account comes from state when the project is bootstrapped.
// Cloud context is omitted when the plan has no AWS provider.
func CommandHeaderFromProjects(sty *styles.Styles, commandTitle string, planPrj plantypes.Project, statePrj state.Project) string {
	return RenderCommandHeaderCompact(
		sty,
		commandTitle,
		strings.TrimSpace(planPrj.Name),
		strings.TrimSpace(planPrj.ID),
		awsHeaderEntries(planPrj, statePrj),
	)
}

func awsHeaderEntries(planPrj plantypes.Project, statePrj state.Project) []HeaderEntry {
	if planPrj.Provider.AWS == nil {
		return nil
	}
	entries := []HeaderEntry{{Key: "Provider", Value: "AWS"}}
	if region := repository.AWSRegionFromPlan(planPrj); region != "" {
		entries = append(entries, HeaderEntry{Key: "Region", Value: region})
	}
	if account := awsAccountFromState(statePrj); account != "" {
		entries = append(entries, HeaderEntry{Key: "Account", Value: account})
	}
	return entries
}

func awsAccountFromState(statePrj state.Project) string {
	if statePrj.Provider.AWS == nil {
		return ""
	}
	return strings.TrimSpace(statePrj.Provider.AWS.AccountID)
}
