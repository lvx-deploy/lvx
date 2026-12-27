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

package cloudbootstrap

import (
	"fmt"
	"strings"

	"lvx-deploy/internal/clioutput"
	"lvx-deploy/internal/clioutput/styles"
	"lvx-deploy/internal/defaults"
)

// FormatAccountMismatchText renders the account mismatch guard document (after stream output).
func FormatAccountMismatchText(sty *styles.Styles, projectAccount, currentAccount string) string {
	body := fmt.Sprintf(
		"Project account: %s\nCurrent account: %s\n\nThis LVX Deploy project is bootstrapped to a different AWS account.\n\nAuthenticate to the project's AWS account and try again.",
		projectAccount, currentAccount,
	)
	doc := clioutput.NewDocument(sty)
	doc.AppendBlock(body)
	doc.ResultTerminal(clioutput.ErrorLine(sty, "AWS account mismatch"), "")
	return doc.String()
}

// FormatNotBootstrappedText renders the not-bootstrapped guard document (after stream output).
func FormatNotBootstrappedText(sty *styles.Styles) string {
	body := "This project is not bootstrapped to a cloud provider account yet.\n\nRun `lvx project bootstrap` to bind it to your cloud provider account before using cloud commands."
	doc := clioutput.NewDocument(sty)
	doc.AppendBlock(body)
	doc.ResultTerminal(clioutput.ErrorLine(sty, "Cloud provider account not bootstrapped"), "")
	return doc.String()
}

// FormatBootstrapSuccessResult renders the Result block after bootstrap progress clioutput.
// Call WriteStreamFooter after the last progress line (trailing section gap on the stream).
func FormatBootstrapSuccessResult(sty *styles.Styles, result Result) string {
	doc := clioutput.NewDocument(sty)
	doc.Section("Result", bootstrapResultBody(sty, result))
	doc.ResultTerminal(clioutput.SuccessLine(sty, "READY"), "")
	return doc.String()
}

func bootstrapResultBody(sty *styles.Styles, result Result) string {
	body := clioutput.NewDocument(sty)
	switch result.Outcome {
	case OutcomeAlreadyBound:
		body.AppendLine(clioutput.StatusLine(sty, clioutput.CheckboxSuccess, "Already bootstrapped to this AWS account"))
	default:
		body.AppendLine(clioutput.StatusLine(sty, clioutput.CheckboxSuccess, "Project bootstrapped to AWS account "+result.AccountID))
	}
	body.AppendLine(clioutput.StatusLine(sty, clioutput.CheckboxSuccess, "Deploy role assumption verified"))
	if result.StateWritten {
		stateLabel := defaults.StateFileName + " updated"
		if result.StateCreated {
			stateLabel = defaults.StateFileName + " created"
		}
		body.AppendLine(clioutput.StatusLine(sty, clioutput.CheckboxSuccess, stateLabel))
		body.AppendPlanEntryChange(result.StateProviderBefore, result.StateProviderAfter)
	}
	return strings.Join(body.Lines(), "\n")
}

// FormatBootstrapOperatorRoleFailure renders invalid operator role bootstrap failure (after progress).
func FormatBootstrapOperatorRoleFailure(sty *styles.Styles, err error, fix string) string {
	return FormatBootstrapProgressFailure(sty, "Operator Role", err.Error(), fix)
}

// FormatBootstrapProgressFailure renders a bootstrap failure Result block after streamed step clioutput.
// Call WriteStreamFooter after the last progress line (trailing section gap on the stream).
func FormatBootstrapProgressFailure(sty *styles.Styles, checkName, detail, fix string) string {
	check := clioutput.NewDocument(sty)
	check.AppendLine(clioutput.StatusBadge(sty, "FAIL") + " " + clioutput.BoldHeading(sty, checkName))
	check.AppendBlock(strings.TrimSpace(detail))
	check.AppendBlock(strings.TrimSpace(fix))
	doc := clioutput.NewDocument(sty)
	doc.Section("Result", strings.Join(check.Lines(), "\n"))
	doc.ResultTerminal(clioutput.ErrorLine(sty, "FAILED"), "")
	return doc.String()
}
