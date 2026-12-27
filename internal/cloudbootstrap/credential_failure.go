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
	"errors"
	"fmt"
	"os"
	"strings"

	"lvx-deploy/internal/clioutput"
	"lvx-deploy/internal/clioutput/styles"
	"lvx-deploy/internal/repository"
	"lvx-deploy/internal/types/common"
	plantypes "lvx-deploy/internal/types/plan"
)

const credentialCheckName = "Credential Resolution"

// SessionFailureContext carries command chrome when rendering session-open failures.
type SessionFailureContext struct {
	Command            string
	ProjectName        string
	ProjectID          string
	Region             string
	Profile            string
	Account            string
	PreflightStyle     bool
	HeaderAlreadyShown bool
}

// SessionFailureContextFromPlan fills project context from the plan file.
func SessionFailureContextFromPlan(plan plantypes.Project, command string) SessionFailureContext {
	return SessionFailureContext{
		Command:     command,
		ProjectName: plan.Name,
		ProjectID:   plan.ID,
		Region:      repository.AWSRegionFromPlan(plan),
		Profile:     repository.ResolveAWSProfile(plan),
	}
}

// SessionFailureContextFromRepo reads the plan and builds session failure context.
func SessionFailureContextFromRepo(repo repository.Repository, command string) SessionFailureContext {
	plan, err := repo.ReadPlan()
	if err != nil {
		return SessionFailureContext{Command: command}
	}
	ctx := SessionFailureContextFromPlan(plan, command)
	stateProj, err := repo.ReadState()
	if err != nil {
		return ctx
	}
	if stateProj.Provider.AWS != nil {
		ctx.Account = strings.TrimSpace(stateProj.Provider.AWS.AccountID)
	}
	return ctx
}

// WriteSessionFailure renders bootstrap guard errors and credential resolution failures.
// Returns true when the error was handled and printed.
func WriteSessionFailure(p clioutput.Presenter, sty *styles.Styles, ctx SessionFailureContext, err error) bool {
	if err == nil {
		return false
	}
	if WriteGuardFailure(p, sty, ctx, err) {
		return true
	}
	if IsAWSRegionConfigurationError(err) {
		_ = clioutput.PresentBlock(p, FormatAWSRegionFailure(sty, ctx, err))
		return true
	}
	if !IsCredentialResolutionError(err) {
		return false
	}
	_ = clioutput.PresentBlock(p, FormatCredentialResolutionFailure(sty, ctx, err))
	return true
}

// IsCredentialResolutionError reports operator credential or profile configuration problems.
func IsCredentialResolutionError(err error) bool {
	if IsAWSRegionConfigurationError(err) {
		return false
	}
	for err != nil {
		msg := strings.ToLower(err.Error())
		if strings.Contains(msg, "no aws credentials resolved") ||
			strings.Contains(msg, "failed to load aws configuration") ||
			strings.Contains(msg, "sts:getcalleridentity failed") {
			return true
		}
		err = errors.Unwrap(err)
	}
	return false
}

// CredentialResolutionDetail returns a short user-facing headline for credential errors.
func CredentialResolutionDetail(err error) string {
	msgs := unwrapErrorMessages(err)
	if credentialResolutionNeedsSSO(msgs) {
		return "AWS SSO session expired or not logged in"
	}
	for _, msg := range msgs {
		lower := strings.ToLower(msg)
		if strings.Contains(lower, "expiredtoken") {
			return "AWS temporary credentials expired"
		}
	}
	for _, msg := range msgs {
		if strings.Contains(strings.ToLower(msg), "no aws credentials resolved") {
			continue
		}
		if strings.Contains(msg, "RequestID:") || len(msg) > 240 {
			continue
		}
		trimmed := strings.TrimSpace(msg)
		if trimmed != "" {
			return trimmed
		}
	}
	return "Could not authenticate to AWS"
}

// CredentialResolutionFix returns remediation text for credential resolution failures.
func CredentialResolutionFix(sty *styles.Styles, ctx SessionFailureContext, err error) string {
	msgs := unwrapErrorMessages(err)
	profile := strings.TrimSpace(ctx.Profile)
	hintProfile := credentialHintProfile(ctx)
	account := strings.TrimSpace(ctx.Account)
	ssoLogin := func(name string) string {
		return "`" + clioutput.InfoLine(sty, "aws sso login --profile "+name) + "`"
	}

	if credentialResolutionNeedsSSO(msgs) && profile != "" {
		var lines []string
		lines = append(lines, "Run "+ssoLogin(profile), "")
		if account != "" {
			lines = append(lines, fmt.Sprintf("This project is bound to AWS account %s.", account))
			lines = append(lines, fmt.Sprintf("This project uses profile %s. To use a different profile it must also belong to the same account.", profile))
		} else {
			lines = append(lines, "To use a different profile, set .lvx-deploy/local.yaml or AWS_PROFILE.")
		}
		return strings.Join(lines, "\n")
	}

	if credentialResolutionExpiredToken(msgs) && !credentialResolutionNeedsSSO(msgs) {
		var lines []string
		if profile != "" {
			lines = append(lines, "Refresh the credentials for profile "+profile+".", "")
			lines = append(lines, "LVX is already using that profile.")
			lines = append(lines, "If it is an SSO profile, run "+ssoLogin(profile)+".")
			if account != "" {
				lines = append(lines, credentialBoundAccountReach(account))
			}
		} else {
			lines = append(lines, "Refresh the AWS credentials in your environment.", "")
			lines = append(lines, "If you use SSO, select a profile, then run "+ssoLogin(hintProfile)+".")
			if account != "" {
				lines = append(lines, credentialBoundAccountReach(account))
			}
		}
		return strings.Join(lines, "\n")
	}

	planCmd := "`lvx project edit --aws-profile %s`"
	if strings.EqualFold(ctx.Command, "Bootstrap") {
		planCmd = "`lvx project bootstrap --aws-profile %s`"
	}
	fix := fmt.Sprintf(
		"LVX Deploy resolves AWS profiles (in order):\n"+
			"  1. .lvx-deploy/local.yaml profile         →  copy docs/examples/local.yaml\n"+
			"  2. provider.aws.profile in lvx-plan.yaml  →  "+planCmd+"\n"+
			"  3. AWS_PROFILE environment variable       →  `export AWS_PROFILE=%s`",
		hintProfile, hintProfile,
	)
	fix += "\n\nThen log in: " + ssoLogin(hintProfile)
	if account != "" {
		fix += "\n\n" + credentialBoundAccountReach(account)
	}
	return fix
}

// FormatCredentialResolutionFailure renders the compact document-style credential failure.
func FormatCredentialResolutionFailure(sty *styles.Styles, ctx SessionFailureContext, err error) string {
	detail := CredentialResolutionDetail(err)
	fix := CredentialResolutionFix(sty, ctx, err)

	doc := clioutput.NewDocument(sty)
	appendSessionFailureHeader(doc, sty, ctx)
	doc.AppendBlock(formatCredentialCheckLine(sty, detail))
	if strings.TrimSpace(fix) != "" {
		doc.FixesSection([]clioutput.FixEntry{{
			Name: credentialCheckName,
			Fix:  fix,
			Kind: clioutput.CheckboxFail,
		}})
	}
	if ctx.PreflightStyle {
		doc.ResultTerminal(clioutput.ErrorLine(sty, "NOT READY"), clioutput.PreflightResultCountsDetail(1, 0))
	} else {
		doc.ResultTerminal(clioutput.ErrorLine(sty, "FAILED"), "")
	}
	return doc.String()
}

// FormatBootstrapCredentialFailure renders bootstrap-specific credential failure after progress clioutput.
func FormatBootstrapCredentialFailure(sty *styles.Styles, ctx SessionFailureContext, err error) string {
	detail := CredentialResolutionDetail(err)
	fix := CredentialResolutionFix(sty, ctx, err)
	return FormatBootstrapProgressFailure(sty, credentialCheckName, detail, fix)
}

func appendSessionFailureHeader(doc *clioutput.Document, sty *styles.Styles, ctx SessionFailureContext) {
	if ctx.HeaderAlreadyShown {
		return
	}
	doc.CommandHeader(clioutput.RenderCommandHeaderCompact(sty, ctx.Command, ctx.ProjectName, ctx.ProjectID, credentialFailureHeaderEntries(ctx)))
}

func credentialFailureHeaderEntries(ctx SessionFailureContext) []clioutput.HeaderEntry {
	var entries []clioutput.HeaderEntry
	if strings.TrimSpace(ctx.Region) != "" {
		entries = []clioutput.HeaderEntry{
			{Key: "Provider", Value: "AWS"},
			{Key: "Region", Value: ctx.Region},
		}
	} else {
		entries = []clioutput.HeaderEntry{
			{Key: "Provider", Value: string(common.ProviderAWS)},
		}
	}
	if account := strings.TrimSpace(ctx.Account); account != "" {
		entries = append(entries, clioutput.HeaderEntry{Key: "Account", Value: account})
	}
	return entries
}

func formatCredentialCheckLine(sty *styles.Styles, detail string) string {
	label := clioutput.StatusBadge(sty, "FAIL") + " "
	return fmt.Sprintf("%s%-26s %s", label, credentialCheckName, detail)
}

func credentialHintProfile(ctx SessionFailureContext) string {
	hintProfile := strings.TrimSpace(ctx.Profile)
	if hintProfile == "" {
		hintProfile = strings.TrimSpace(os.Getenv("AWS_PROFILE"))
	}
	if hintProfile == "" {
		hintProfile = "<profile-name>"
	}
	return hintProfile
}

func credentialBoundAccountReach(account string) string {
	return fmt.Sprintf("This project is bound to AWS account %s. The profile must reach that account.", account)
}

func credentialResolutionExpiredToken(msgs []string) bool {
	for _, msg := range msgs {
		if strings.Contains(strings.ToLower(msg), "expiredtoken") {
			return true
		}
	}
	return false
}

func credentialResolutionNeedsSSO(msgs []string) bool {
	for _, msg := range msgs {
		lower := strings.ToLower(msg)
		if !strings.Contains(lower, "sso") {
			continue
		}
		if strings.Contains(lower, "token") ||
			strings.Contains(lower, "login") ||
			strings.Contains(lower, "cached credentials") ||
			strings.Contains(lower, "invalidgrant") ||
			strings.Contains(lower, "oidc") {
			return true
		}
	}
	return false
}

func unwrapErrorMessages(err error) []string {
	var out []string
	for err != nil {
		next := errors.Unwrap(err)
		msg := err.Error()
		if next != nil {
			suffix := ": " + next.Error()
			if before, ok := strings.CutSuffix(msg, suffix); ok {
				msg = before
			}
		}
		out = append(out, msg)
		err = next
	}
	return out
}
