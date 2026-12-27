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
	"strings"

	"lvx-deploy/internal/clioutput"
	"lvx-deploy/internal/clioutput/styles"
	"lvx-deploy/internal/deploy/snapshot"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

// formatResumeState renders the "Resume State" section when one or more state
// network, services, endpoints, or images need a follow-up deploy (journals,
// WAITING endpoints, failed or in-flight image builds). Returns an empty string
// when there is nothing to surface.
func (f *Formatter) formatResumeState() string {
	var blocks []string

	if f.diff == nil || f.diff.State == nil {
		return ""
	}

	if f.diff.State.Network != nil {
		if block := f.resumeBlockForNetwork(f.diff.State.Network); block != "" {
			blocks = append(blocks, block)
		}
	}

	for _, si := range f.diff.State.Assets.StateImages {
		if block := f.resumeBlockForImage(si, f.planImageByID()); block != "" {
			blocks = append(blocks, block)
		}
	}

	for _, service := range f.diff.State.Services {
		if block := f.resumeBlockForService(service); block != "" {
			blocks = append(blocks, block)
		}
	}

	for _, endpoint := range f.diff.State.Endpoints {
		if block := f.resumeBlockForEndpoint(endpoint); block != "" {
			blocks = append(blocks, block)
		}
	}

	if len(blocks) == 0 {
		return ""
	}

	return strings.Join(blocks, "\n")
}

// planClosingDeployHint returns a context-specific deploy line for Resume State (document footer).
// Empty when resume blocks do not imply a single deploy follow-up. A non-empty hint replaces
// the generic "apply these changes" line.
func (f *Formatter) planClosingDeployHint() string {
	if f.diff == nil || f.diff.State == nil {
		return ""
	}

	for _, endpoint := range f.diff.State.Endpoints {
		if endpoint.State.Status != state.EndpointStatusWaiting {
			continue
		}
		if hint := endpointWaitingNextStep(endpoint.State.WaitingOn); hint != "" {
			return hint
		}
	}

	return imageResumeDeployHint(snapshot.CommonImageAction(f.diff))
}

// resumeEmbedsDeployHint reports a deploy instruction already printed inside Resume State,
// so the generic apply line would repeat it.
func (f *Formatter) resumeEmbedsDeployHint() bool {
	if f.diff == nil || f.diff.State == nil {
		return false
	}
	closing := f.planClosingDeployHint()
	if snapshot.FoundationRepairNeeded(f.diff.State.Network) &&
		foundationRepairHint != closing {
		return true
	}
	for _, si := range f.diff.State.Assets.StateImages {
		hint := imageResumeDeployHint(snapshot.AssessImage(f.diff, si).Action)
		if hint != "" && hint != closing {
			return true
		}
	}
	return false
}

const foundationRepairHint = "Run `lvx deploy` to repair foundation"

// imageResumeDeployHint renders a snapshot-assessed image follow-up.
func imageResumeDeployHint(action snapshot.ImageAction) string {
	switch action {
	case snapshot.RetryImage:
		return "Run `lvx deploy` to retry the image build"
	case snapshot.WatchImage:
		return "Run `lvx deploy` to resume the image build and watch progress"
	default:
		return ""
	}
}

func (f *Formatter) planImageByID() map[string]plan.Image {
	out := make(map[string]plan.Image)
	if f.diff == nil || f.diff.Plan == nil {
		return out
	}
	for _, pi := range f.diff.Plan.Assets.Images {
		out[pi.ID] = pi
	}
	return out
}

func imageResumeLabel(pi plan.Image, si state.Image) string {
	name := si.Name
	if pi.Name != "" {
		name = pi.Name
	}
	if name == "" {
		name = si.ID
	}
	if name != "" && name != si.ID {
		return fmt.Sprintf("%q (%s)", name, si.ID)
	}
	return si.ID
}

// resumeBlockForImage surfaces failed or in-flight image builds recorded in state.
func (f *Formatter) resumeBlockForImage(si state.Image, planByID map[string]plan.Image) string {
	facts := snapshot.AssessImage(f.diff, si)
	if !facts.ShowBlock {
		return ""
	}
	c := f.sty
	pi := planByID[si.ID]
	label := imageResumeLabel(pi, si)

	var header string
	switch {
	case facts.Action == snapshot.RetryImage:
		header = fmt.Sprintf("  Image %s - build %s", label, c.Error("failed"))
	case facts.Action == snapshot.WatchImage:
		header = fmt.Sprintf("  Image %s - build %s", label, c.Warning("in progress"))
	default:
		return ""
	}

	if errBody := formatResumeImageBuildError(si.Build.Error); errBody != "" {
		header += "\n" + errBody
	} else if si.Build.Worker != nil && strings.TrimSpace(si.Build.Worker.InstanceID) != "" {
		header += fmt.Sprintf("\n    Worker: %s", si.Build.Worker.InstanceID)
	}

	// A single shared follow-up is the document footer. Differing hints stay with the image,
	// separated from the error or worker line.
	hint := imageResumeDeployHint(facts.Action)
	if hint != "" && hint != f.planClosingDeployHint() {
		return header + "\n\n    " + clioutput.InfoLine(c, hint)
	}
	return header
}

// formatResumeImageBuildError renders the full build error for Resume State (not
// truncated - unlike compact plan notes).
func formatResumeImageBuildError(err *common.StagingError) string {
	if err == nil {
		return ""
	}
	msg := strings.TrimSpace(err.Message)
	if msg == "" {
		return ""
	}
	lines := strings.Split(msg, "\n")
	var out []string
	first := true
	for _, line := range lines {
		line = strings.TrimRight(line, " \t")
		if line == "" {
			continue
		}
		if first {
			out = append(out, fmt.Sprintf("    Error: %s", line))
			first = false
			continue
		}
		out = append(out, fmt.Sprintf("           %s", line))
	}
	return strings.Join(out, "\n")
}

// resumeBlockForNetwork produces the per-network resume block, or "" if the
// network has no actionable journal state.
func (f *Formatter) resumeBlockForNetwork(network *types.Network) string {
	if block := f.resumeBlockForFoundationReadiness(network); block != "" {
		return block
	}
	j := network.State.AWSDeployJournal()
	return f.resumeJournalBlock(j, snapshot.NetworkResources, func(opLabel, statusLabel, stepDisplay string, hasStep bool) string {
		if hasStep {
			return fmt.Sprintf("  Network - %s %s, stopped at: %s", opLabel, statusLabel, stepDisplay)
		}
		return fmt.Sprintf("  Network - %s %s", opLabel, statusLabel)
	})
}

// resumeBlockForService produces the per-service resume block, or "" if the
// service has no actionable journal state.
func (f *Formatter) resumeBlockForService(service types.Service) string {
	j := service.State.DeployJournal
	name := service.DisplayName()
	deploying := service.State.Status == state.ServiceStatusDeploying
	return f.resumeJournalBlock(j, nil, func(opLabel, statusLabel, stepDisplay string, hasStep bool) string {
		if hasStep && deploying {
			return fmt.Sprintf("  Service %q - starting in AWS (%s), stopped at: %s",
				name, statusLabel, stepDisplay)
		}
		if hasStep {
			return fmt.Sprintf("  Service %q - %s %s, stopped at: %s",
				name, opLabel, statusLabel, stepDisplay)
		}
		return fmt.Sprintf("  Service %q - %s %s", name, opLabel, statusLabel)
	})
}

func (f *Formatter) resumeBlockForFoundationReadiness(network *types.Network) string {
	if !snapshot.FoundationRepairNeeded(network) {
		return ""
	}
	c := f.sty
	return fmt.Sprintf("  Network - foundation public routing needs repair\n    %s",
		clioutput.InfoLine(c, foundationRepairHint))
}

// resumeBlockForEndpoint produces the per-endpoint resume block for WAITING
// soft-stops or failed/interrupted journals. Returns "" when nothing to surface.
func (f *Formatter) resumeBlockForEndpoint(endpoint types.Endpoint) string {
	facts := snapshot.AssessEndpoint(endpoint)
	if facts.Waiting {
		endpoint.State.WaitingOn = facts.WaitingOn
		return f.resumeBlockForEndpointWaiting(endpoint)
	}

	if endpoint.State.AWS == nil {
		return ""
	}
	j := endpoint.State.AWS.DeployJournal
	label := endpoint.DisplayName()
	return f.resumeJournalBlock(j, nil, func(opLabel, statusLabel, stepDisplay string, hasStep bool) string {
		if hasStep {
			return fmt.Sprintf("  Endpoint %s - %s %s, stopped at: %s",
				label, opLabel, statusLabel, stepDisplay)
		}
		return fmt.Sprintf("  Endpoint %s - %s %s", label, opLabel, statusLabel)
	})
}

// resumeJournalBlock renders a failed or interrupted deploy journal for Resume State.
func (f *Formatter) resumeJournalBlock(
	j *state.AWSDeployJournal,
	resourcesFn func(*state.AWSDeployJournal) []state.AWSDeployResource,
	formatHeader func(opLabel, statusLabel, stepDisplay string, hasStep bool) string,
) string {
	facts := snapshot.AssessJournal(j)
	if !facts.Actionable {
		return ""
	}
	c := f.sty
	displayOp := facts.Operation
	statusLabel := c.Error(string(j.Status))
	opLabel := string(displayOp)
	stepDisplay := stepName(j.CurrentStep)

	hasStep := stepDisplay != ""
	header := formatHeader(opLabel, statusLabel, stepDisplay, hasStep)
	if j.Error != "" {
		header += fmt.Sprintf("\n    Error: %s", j.Error)
	}

	var lines []string
	lines = append(lines, header)
	resources := facts.Resources
	if resourcesFn != nil {
		resources = resourcesFn(j)
	}
	lines = resumeBlankLineBeforeResources(lines, j, resources)
	lines = appendJournalResourceLines(lines, c, displayOp, resources)
	return strings.Join(lines, "\n")
}

func resumeBlankLineBeforeResources(lines []string, j *state.AWSDeployJournal, resources []state.AWSDeployResource) []string {
	if j != nil && j.Error != "" && len(resources) > 0 {
		return append(lines, "")
	}
	return lines
}

func journalResourcesHeading(op state.Operation) string {
	if op == state.OperationDelete {
		return "Resources pending deletion:"
	}
	return "Resources preserved:"
}

func appendJournalResourceLines(lines []string, sty *styles.Styles, op state.Operation, resources []state.AWSDeployResource) []string {
	if len(resources) == 0 {
		return lines
	}
	lines = append(lines, "    "+journalResourcesHeading(op))
	for _, r := range resources {
		lines = append(lines, resumeResourceLine(sty, r.Kind, resourceIdentifier(r)))
	}
	return lines
}

func resumeResourceLine(sty *styles.Styles, kind, idSuffix string) string {
	return fmt.Sprintf("    %s %s", clioutput.Bullet(sty), kind+idSuffix)
}

// resumeBlockForEndpointWaiting describes pending endpoint DNS work.
func (f *Formatter) resumeBlockForEndpointWaiting(endpoint types.Endpoint) string {
	waitingOn := endpoint.State.WaitingOn
	if waitingOn == "" {
		waitingOn = state.EndpointWaitingOnDNSValidation
	}
	return fmt.Sprintf("  Endpoint %s - waiting on %s",
		resumeEndpointTitle(endpoint), endpointWaitingOnPhrase(waitingOn))
}

func resumeEndpointTitle(endpoint types.Endpoint) string {
	name := strings.TrimSpace(endpoint.DisplayName())
	if name == "" {
		return endpoint.ID
	}
	if name == strings.ToLower(name) && !strings.Contains(name, " ") {
		return strings.ToUpper(name)
	}
	return name
}

func endpointWaitingOnPhrase(on state.EndpointWaitingOn) string {
	switch on {
	case state.EndpointWaitingOnDNSValidation:
		return "DNS validation"
	case state.EndpointWaitingOnEndpointDNS:
		return "endpoint DNS"
	default:
		return "DNS"
	}
}

func endpointWaitingNextStep(waitingOn state.EndpointWaitingOn) string {
	switch waitingOn {
	case state.EndpointWaitingOnDNSValidation:
		return "Run `lvx deploy` after creating the ACM validation CNAME"
	case state.EndpointWaitingOnEndpointDNS:
		return "Run `lvx deploy` after pointing the hostname at the load balancer (replace conflicting exact records; wildcards can remain)"
	default:
		return "Run `lvx deploy` after configuring DNS"
	}
}

// journalResumeActionable reports whether a journal indicates a failed or
// interrupted deploy that deploy should resume from. A running journal whose
// current step already succeeded is not actionable - it only tracks a later
// phase (for example ingress after foundation) or a completed foundation-only
// network.
func stepName(key string) string {
	if key == "" {
		return ""
	}
	if name, ok := types.StepDisplayName[key]; ok {
		return name
	}
	if name, ok := types.ServiceStepDisplayName[key]; ok {
		return name
	}
	if name, ok := types.EndpointStepDisplayName[key]; ok {
		return name
	}
	if name, ok := types.KeyStepDisplayName[key]; ok {
		return name
	}
	return key
}

// snapshot.PresentResources returns the JournalResource entries whose status is Present,
// in a stable sorted order by resource key.
func resourceIdentifier(r state.AWSDeployResource) string {
	if r.ID != "" {
		return fmt.Sprintf(" (%s)", r.ID)
	}
	if r.Name != "" {
		return fmt.Sprintf(" (%s)", r.Name)
	}
	return ""
}
