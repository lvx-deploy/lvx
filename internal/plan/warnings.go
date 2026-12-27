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
	"errors"
	"fmt"
	"strings"

	"lvx-deploy/internal/clioutput"
	"lvx-deploy/internal/deploypolicy"
	"lvx-deploy/internal/ec2quota"
	"lvx-deploy/internal/types/plan"
)

func (f *Formatter) formatWarningsBody() string {
	facts := deploypolicy.Assess(f.diff, f.quotaShortfalls, f.availableTokens)
	var warnings []string
	warnings = append(warnings, f.credentialDeployWarnings(facts)...)
	warnings = append(warnings, f.networkEdgeDeployWarningLines(facts)...)
	warnings = append(warnings, f.networkFoundationDeployWarningLines(facts)...)
	warnings = append(warnings, f.projectDeleteWarningLines(facts)...)
	warnings = append(warnings, f.quotaShortfallWarningLines(facts)...)
	for _, msg := range f.reconcileWarnings {
		msg = strings.TrimSpace(msg)
		if msg == "" {
			continue
		}
		warnings = append(warnings, clioutput.StatusLine(f.sty, clioutput.CheckboxWarn, msg))
	}

	if len(warnings) == 0 {
		return ""
	}
	return strings.Join(warnings, "\n\n")
}

func (f *Formatter) credentialDeployWarnings(facts deploypolicy.Assessment) []string {
	var lines []string
	for _, issue := range facts.Warnings {
		var msg string
		switch issue.Code {
		case deploypolicy.DockerHubUsernameMissing:
			msg = fmt.Sprintf("Docker Hub credentials are required for image builds (runtime pull-through cache).\n    No Secrets Manager credential is recorded in state and no Docker Hub username is configured in the plan.\n\n    lvx credentials add dockerhub --username <your-username>\n    export %s=<your-dockerhub-pat>", plan.EnvVarDockerHubToken)
		case deploypolicy.DockerHubTokenMissing:
			msg = fmt.Sprintf("Docker Hub credentials are required for image builds (runtime pull-through cache).\n    No Secrets Manager credential is recorded in state and %s is not set.\n\n    export %s=<your-dockerhub-pat>", plan.EnvVarDockerHubToken, plan.EnvVarDockerHubToken)
		case deploypolicy.HuggingFaceTokenMissing:
			msg = fmt.Sprintf("Hugging Face authentication is enabled in your project plan, but %s is not set\n    and no existing Hugging Face credentials secret was found in state.\n\n    export %s=<your-hf-token>", plan.EnvVarHuggingFaceToken, plan.EnvVarHuggingFaceToken)
		}
		if msg != "" {
			lines = append(lines, clioutput.StatusLine(f.sty, clioutput.CheckboxWarn, msg))
		}
	}
	return lines
}

func networkEdgeNotConfiguredMessage(services, endpoints bool) string {
	switch {
	case services && endpoints:
		return "network edge is not configured: run `lvx network edge add` before deploying services or endpoints"
	case endpoints:
		return "network edge is not configured: run `lvx network edge add` before deploying endpoints"
	default:
		return "network edge is not configured: run `lvx network edge add` before deploying services"
	}
}

func networkEdgeNotConfiguredWarning(services, endpoints bool) string {
	label := networkEdgeDeployLabel(services, endpoints)
	return fmt.Sprintf(
		"No network edge configured. New %s deployments will fail until you run `lvx network edge add`",
		label,
	)
}

func networkEdgeDeployLabel(services, endpoints bool) string {
	switch {
	case services && endpoints:
		return "Service and endpoint"
	case endpoints:
		return "Endpoint"
	default:
		return "Service"
	}
}

func foundationWorkerBlockMessage(staging, images, deleting bool) string {
	work := foundationWorkerWork(staging, images)
	if deleting {
		return "network foundation is planned for deletion: run `lvx network foundation restore` before " + work + ", or remove that work from the plan"
	}
	return "network foundation is not enabled: run `lvx network foundation add` before " + work
}

func foundationWorkerBlockWarning(staging, images, deleting bool) string {
	work := foundationWorkerWarningLabel(staging, images)
	if deleting {
		return work + " needs the VPC.\n" +
			"  Network foundation is planned for deletion. Run `lvx network foundation restore`, or remove that work from the plan before deploying the delete."
	}
	return "No network foundation enabled. " + work + " will fail until you run `lvx network foundation add`"
}

func foundationWorkerWork(staging, images bool) string {
	switch {
	case staging && images:
		return "staging models or building images"
	case images:
		return "building images"
	default:
		return "staging models"
	}
}

func foundationWorkerWarningLabel(staging, images bool) string {
	switch {
	case staging && images:
		return "Model staging and image builds"
	case images:
		return "Image builds"
	default:
		return "Model staging"
	}
}

// DeployBlockerError renders an already assessed blocker without deciding deploy
// eligibility. Application code owns the assessment and checks its Blockers.
func DeployBlockerError(assessment deploypolicy.Assessment) error {
	if len(assessment.Blockers) == 0 {
		return nil
	}
	return errors.New(blockerMessage(assessment.Blockers[0]))
}

func blockerMessage(issue deploypolicy.Issue) string {
	switch issue.Code {
	case deploypolicy.EdgeMissing:
		return networkEdgeNotConfiguredMessage(issue.Services, issue.Endpoints)
	case deploypolicy.EdgeNotReady:
		return "network edge is not ready: wait for edge deploy to complete or fix network journal errors"
	case deploypolicy.FoundationMissing, deploypolicy.FoundationDeleting:
		return foundationWorkerBlockMessage(issue.Models, issue.Images, issue.Code == deploypolicy.FoundationDeleting)
	case deploypolicy.ProjectInFlight:
		return clioutput.FormatInFlightBlockedMessage(issue.InFlight, "deploy project deletion")
	case deploypolicy.QuotaShortfall:
		return ec2quota.DeployBlockerMessage(issue.Quota)
	}
	return string(issue.Code)
}

func (f *Formatter) projectDeleteWarningLines(facts deploypolicy.Assessment) []string {
	var lines []string
	for _, issue := range facts.Warnings {
		var msg string
		switch issue.Code {
		case deploypolicy.ProjectInFlight:
			msg = blockerMessage(issue)
		case deploypolicy.ProjectForwardSuppressed:
			msg = "Project is planned for deletion. New or updated components were found in lvx-plan.yaml. They will not be created or changed in AWS. Edit the plan or run `lvx project restore`."
		}
		if msg != "" {
			lines = append(lines, clioutput.StatusLine(f.sty, clioutput.CheckboxWarn, msg))
		}
	}
	return lines
}
func (f *Formatter) networkEdgeDeployWarningLines(facts deploypolicy.Assessment) []string {
	var lines []string
	for _, issue := range facts.Warnings {
		var msg string
		switch issue.Code {
		case deploypolicy.EdgeMissing:
			msg = networkEdgeNotConfiguredWarning(issue.Services, issue.Endpoints)
		case deploypolicy.EdgeNotReady:
			msg = "Network edge is not ready.\n  Wait for edge deploy to complete or fix network journal errors before deploying services or endpoints."
		}
		if msg != "" {
			lines = append(lines, clioutput.StatusLine(f.sty, clioutput.CheckboxWarn, msg))
		}
	}
	return lines
}
func (f *Formatter) networkFoundationDeployWarningLines(facts deploypolicy.Assessment) []string {
	var lines []string
	for _, issue := range facts.Warnings {
		if issue.Code == deploypolicy.FoundationMissing || issue.Code == deploypolicy.FoundationDeleting {
			lines = append(lines, clioutput.StatusLine(f.sty, clioutput.CheckboxWarn, foundationWorkerBlockWarning(issue.Models, issue.Images, issue.Code == deploypolicy.FoundationDeleting)))
		}
	}
	return lines
}
func (f *Formatter) quotaShortfallWarningLines(facts deploypolicy.Assessment) []string {
	var lines []string
	for _, issue := range facts.Warnings {
		if issue.Code != deploypolicy.QuotaShortfall {
			continue
		}
		fam := issue.Quota
		lead := ec2quota.ShortfallPlanWarningLeadLine(fam)
		rest := strings.Split(ec2quota.ShortfallRemediationBlock(fam), "\n")
		lines = append(lines, clioutput.StatusWarnBlock(f.sty, append([]string{lead}, rest...)...))
	}
	return lines
}
