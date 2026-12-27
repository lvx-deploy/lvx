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

package staging

import (
	"fmt"
	"strings"

	"lvx-deploy/internal/clioutput"
	"lvx-deploy/internal/clioutput/styles"
	"lvx-deploy/internal/deploy"
	"lvx-deploy/internal/types/common"
)

// FormatCancelResults renders staging cancel outcome lines (stream continuation after cancel work).
func FormatCancelResults(sty *styles.Styles, result *deploy.StagingCancelResult, names assetNames) string {
	if result == nil {
		return ""
	}
	if result.All {
		return clioutput.StatusLine(sty, clioutput.CheckboxSuccess, "Cancelled all in-progress staging and image build jobs")
	}

	doc := clioutput.NewDocument(sty)
	for i, outcome := range result.Outcomes {
		if i > 0 {
			doc.EnsureGap()
		}
		name := lookupAssetName(outcome, names)
		switch outcome.Result {
		case deploy.StagingCancelOutcomeCancelled:
			line := fmt.Sprintf("Cancelled %s staging for %s (%s)", outcome.Kind, name, outcome.AssetID)
			if msg := strings.TrimSpace(outcome.Message); msg != "" {
				line += ": " + msg
			}
			doc.AppendLine(clioutput.StatusLine(sty, clioutput.CheckboxSuccess, line))
		case deploy.StagingCancelOutcomeSkipped:
			msg := outcome.Message
			if msg == "" {
				msg = "no active staging job"
			}
			doc.AppendLine(clioutput.StatusLine(sty, clioutput.CheckboxWarn,
				fmt.Sprintf("No active job for %s %s (%s): %s", outcome.Kind, name, outcome.AssetID, msg)))
		case deploy.StagingCancelOutcomeError:
			msg := outcome.Message
			if msg == "" {
				msg = "cancel failed"
			}
			doc.AppendLine(clioutput.StatusLine(sty, clioutput.CheckboxFail,
				fmt.Sprintf("Failed to cancel %s %s (%s): %s", outcome.Kind, name, outcome.AssetID, msg)))
		}
	}
	for _, note := range result.Notes {
		doc.EnsureGap()
		doc.AppendLine(clioutput.InfoLine(sty, note))
	}
	if len(result.TerminatedInstances) > 0 {
		doc.EnsureGap()
		doc.AppendLine(fmt.Sprintf("Terminated worker instance(s): %s", strings.Join(result.TerminatedInstances, ", ")))
	}
	return doc.String()
}

func lookupAssetName(outcome deploy.StagingCancelOutcome, names assetNames) string {
	switch outcome.Kind {
	case common.ComponentKindModel:
		if name, ok := names.models[outcome.AssetID]; ok {
			return name
		}
	case common.ComponentKindImage:
		if name, ok := names.images[outcome.AssetID]; ok {
			return name
		}
	}
	return outcome.AssetID
}
