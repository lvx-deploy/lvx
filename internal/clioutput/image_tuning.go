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
	"fmt"
	"maps"
	"strconv"
	"strings"

	"lvx-deploy/internal/clioutput/styles"
	"lvx-deploy/internal/id"
	"lvx-deploy/internal/inferencepolicy"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

// ImageBuildFailureView combines the failed attempt with optional plan context.
// Deploy already prints the worker summary and link, and one hint for all images.
type ImageBuildFailureView struct {
	Image   *plan.Image
	State   state.Image
	Verbose bool
	Deploy  bool
	Hint    common.ImageBuildFailureHint
}

type buildDiagnosis struct {
	title, explanation string
	fixes              []FixEntry
}

// Only fixed text, the image ID and validated numeric limits belong in fixes.
// Worker log lines are evidence, never command text.
func diagnoseBuild(sty *styles.Styles, si state.Image, sequences, context int) buildDiagnosis {
	var d buildDiagnosis
	add := func(name, fix string) {
		d.fixes = append(d.fixes, FixEntry{Name: name, Fix: fix, Kind: CheckboxFail})
	}
	limit := func(name, flag string, value int, tradeoff string) {
		action := "Set a lower value with --runtime-arg " + flag + "=<value>."
		if value > 0 {
			action = InfoLine(sty, fmt.Sprintf("lvx image edit %s --runtime-arg %s=%d", si.ID, flag, value))
		}
		add(name, JoinPeerCommandHints([]string{action, tradeoff}))
	}
	gpu := func() {
		add("Use a GPU with more memory", "Check instance pricing and GPU memory for both the build and service.")
	}
	switch inferencepolicy.BuildFailure(si.Build.Error) {
	case inferencepolicy.MambaCache:
		d.title = "Mamba cache allocation failure"
		d.explanation = "vLLM needs one Mamba cache block per sequence."
		requested, available, suggested := inferencepolicy.MambaLimits(si.Build.Error, sequences)
		if requested > 0 {
			d.explanation = fmt.Sprintf("vLLM requested %d sequences but had only %d Mamba cache blocks.", requested, available)
		}
		limit("Reduce the maximum sequence count", "max-num-seqs", suggested, "This may reduce throughput.")
		gpu()
	case inferencepolicy.KVCache:
		d.title = "Insufficient KV cache"
		d.explanation = "The available cache cannot hold the requested context."
		limit("Shorten the context", "max-model-len", context/2, "The limit covers the prompt and output for every service using this image.")
		gpu()
	case inferencepolicy.CUDAMemory:
		d.title = "CUDA ran out of GPU memory"
		add("Check the model size and runtime overhead", "To use a smaller checkpoint, create a new image.")
		gpu()
	case inferencepolicy.GPUReservation:
		d.title = "Free GPU memory is below the requested reservation"
		add("Check for other GPU processes", "Try a lower --runtime-arg gpu-memory-utilization=<fraction> if the model and cache still fit.")
	case inferencepolicy.HostMemory:
		d.title = "The container was killed for memory pressure"
		d.explanation = "A container kill alone does not establish a GPU memory shortage."
		add("Check host RAM and container limits", "Compare system memory and pricing on available build instances.")
	case inferencepolicy.UnsupportedArchitecture:
		d.title = "Unsupported model architecture"
		d.explanation = "Check the model against the pinned vLLM version. Use a new image to change either one."
	}
	return d
}

// FormatImageBuildFailure renders the follow-up block below a staging row or
// deployment failure. The caller owns the image label and spacing between images.
func FormatImageBuildFailure(sty *styles.Styles, v ImageBuildFailureView) string {
	si, img := v.State, v.Image
	e := si.Build.Error
	doc := NewDocument(sty)
	changed := v.planChanged()
	inputs := si.Build.Inputs
	if inputs == nil && !changed && img != nil && img.Resolved != nil {
		inputs = &state.ImageBuildInputs{
			InstanceType: img.InstanceType, RuntimeArgs: img.Inference.RuntimeArgs,
		}
	}
	// These two optional hints use integer inputs only. All other forms are left to vLLM.
	var sequences, context int
	if inputs != nil {
		if n, err := strconv.Atoi(inputs.RuntimeArgs["max-num-seqs"]); err == nil && n > 0 {
			sequences = n
		}
		if n, err := strconv.Atoi(inputs.RuntimeArgs["max-model-len"]); err == nil && n > 0 {
			context = n
		}
	}
	d := diagnoseBuild(sty, si, sequences, context)
	if v.Deploy && !changed && img != nil {
		if summary := plan.ImageDisplaySummary(*img); summary != "" {
			if img.InstanceType != "" {
				summary += " / " + img.InstanceType
			}
			doc.AppendLine(summary)
		}
	}
	if d.title != "" {
		doc.LeadStatus(CheckboxFail, d.title)
		if d.explanation != "" {
			doc.AppendLine("    " + d.explanation)
		}
	} else if !v.Deploy {
		doc.LeadStatus(CheckboxFail, common.ImageBuildFailureSummary(e))
	}
	if v.Verbose {
		v.configuration(doc, inputs, changed)
	}
	v.nextSteps(doc, d, changed)
	if v.Verbose {
		v.diagnostics(doc)
	} else if !v.Deploy {
		doc.AppendBlock(common.ImageBuildFailureLogLine(e))
		if common.ImageBuildFailureHasDiagnostics(e) {
			doc.ActionHint("Run `lvx staging -v` for captured diagnostics")
		}
	}
	return indentBuildText(strings.TrimSuffix(doc.String(), "\n"), StreamSubphaseIndent)
}

func (v ImageBuildFailureView) nextSteps(doc *Document, d buildDiagnosis, changed bool) {
	si, img, sty := v.State, v.Image, doc.sty
	if warning, artifacts := v.retryBlocker(changed); warning != "" {
		doc.LeadStatus(CheckboxWarn, warning)
		if artifacts && si.ID != "" {
			doc.ActionHint("Review lvx image delete " + si.ID + " and deploy the deletion first.")
		}
		return
	}
	switch {
	case d.title == "":
		steps := "Check the build logs to identify the cause before retrying."
		if common.ImageBuildFailureHasDiagnostics(si.Build.Error) {
			steps = "Check the build logs and captured diagnostics before retrying."
		}
		doc.Section("Next steps", "    "+steps)
		if si.Status == state.ImageStatusError && si.Build.Status == common.StagingTaskStatusFailed && id.IsImageID(si.ID) {
			doc.ActionHint("Run lvx image diagnose " + si.ID + " to prepare a troubleshooting prompt. Nothing is sent.")
		}
	case len(d.fixes) > 0 && si.CanRetune() && img != nil && img.Resolved != nil && si.ID != "":
		if v.Verbose {
			doc.Section("Fixes", indentBuildText(FormatFixesBody(sty, d.fixes), "  "))
			doc.Section("Retry", InfoLine(sty, "    lvx plan\n    lvx deploy"))
		} else {
			first := d.fixes[0]
			doc.Section("Suggested fix", indentBuildText(first.Name+"\n"+first.Fix, "    "))
			doc.ActionHint("After making changes, review lvx plan and retry with lvx deploy.")
		}
		doc.LeadStatus(CheckboxWarn, "Retrying can incur additional GPU charges.")
	case len(d.fixes) > 0:
		doc.ActionHint("Check the image and build status with lvx staging before editing.")
	}
}

// RetryBlocker reports the first condition that requires attention before retrying.
func (v ImageBuildFailureView) RetryBlocker() string {
	warning, _ := v.retryBlocker(v.planChanged())
	return warning
}

func (v ImageBuildFailureView) retryBlocker(changed bool) (warning string, artifacts bool) {
	si, img := v.State, v.Image
	switch {
	case si.HasPendingDeletion() || (img != nil && img.OnDeploy == common.ActionDelete):
		return "Deletion is pending. Review lvx plan before continuing.", false
	case state.ImageBuildActive(si):
		return "Wait for the build worker to stop. Check progress with lvx staging.", false
	case si.Build.Destination.AMIID != "" || len(si.Build.Destination.RootSnapshotIDs) != 0:
		return "Build artifacts remain. Review the cleanup before replacing the image.", true
	case changed:
		return "The plan has changed since this attempt. Review lvx plan before retrying.", false
	default:
		return "", false
	}
}

func (v ImageBuildFailureView) planChanged() bool {
	if v.Image == nil || v.Image.Resolved == nil {
		return false
	}
	img, b := v.Image, v.State.Build
	if img.ID != v.State.ID || img.ModelID != v.State.ModelID || (b.Destination.Fingerprint != "" && b.Destination.Fingerprint != img.Resolved.Fingerprint) {
		return true
	}
	if in := b.Inputs; in != nil {
		return in.Fingerprint != img.Resolved.Fingerprint || in.InstanceType != img.InstanceType ||
			!maps.Equal(in.RuntimeArgs, img.Inference.RuntimeArgs)
	}
	return v.State.InstanceType != "" && v.State.InstanceType != img.InstanceType
}

func indentBuildText(text, indent string) string {
	lines := strings.Split(text, "\n")
	for i, line := range lines {
		if line != "" {
			lines[i] = indent + line
		}
	}
	return strings.Join(lines, "\n")
}

func buildField(sty *styles.Styles, label, value string) string {
	label = fmt.Sprintf("%-18s", label)
	if sty.Enabled() {
		label = sty.Muted(label)
	}
	return "    " + label + value
}

func (v ImageBuildFailureView) configuration(doc *Document, in *state.ImageBuildInputs, changed bool) {
	var rows []string
	field := func(label, value string) {
		if value != "" {
			rows = append(rows, buildField(doc.sty, label, value))
		}
	}
	if img := v.Image; !changed && img != nil && img.Resolved != nil {
		r := img.Resolved
		model := r.Model.Source.HFRepoID()
		if model == "" {
			model = r.Model.Ref
		}
		field("Model", model)
		runtime := string(r.Runtime.Type)
		if r.Runtime.Type == plan.RuntimeTypeVLLM {
			runtime = "vLLM"
		}
		field("Runtime", strings.TrimSpace(runtime+" "+r.Runtime.Tag))
	}
	if in != nil {
		field("Instance", in.InstanceType)
		if len(in.RuntimeArgs) == 0 {
			field("Runtime args", "Runtime defaults")
		}
		for _, arg := range in.RuntimeArgs.Argv() {
			field("Runtime arg", strings.TrimPrefix(arg, "--"))
		}

	} else {
		field("Instance", v.State.InstanceType)
	}
	if len(rows) > 0 {
		doc.Section("Configuration", strings.Join(rows, "\n"))
	}
}

// Keep raw log text out of the diagnostic fields, even if it resembles a
// worker label. Legacy workers may only have text and no container snapshot.
func (v ImageBuildFailureView) diagnostics(doc *Document) {
	b := v.State.Build
	e := b.Error
	var rows, logs []string
	link := common.ImageBuildFailureLogLine(e)
	if e != nil {
		c := e.Container
		if c != nil {
			if c.Status != "" {
				rows = append(rows, buildField(doc.sty, "Container", c.Status))
			}
			if c.ExitCode != nil {
				rows = append(rows, buildField(doc.sty, "Exit code", strconv.Itoa(*c.ExitCode)))
			}
			if c.OOMKilled != nil {
				killed := "No"
				if *c.OOMKilled {
					killed = "Yes"
				}
				rows = append(rows, buildField(doc.sty, "OOM killed", killed))
			}
		}
		for i, line := range e.Diagnostics {
			if line == "Container startup errors and recent logs:" || line == "Recent container logs (last 20 lines):" {
				logs = e.Diagnostics[i+1:]
				break
			}
			if c != nil && c.Status != "" && c.ExitCode != nil && c.OOMKilled != nil &&
				line == fmt.Sprintf("Container: %s; exit code: %d; OOM killed: %t", c.Status, *c.ExitCode, *c.OOMKilled) {
				continue
			}
			if line != link && strings.TrimSpace(line) != "" {
				rows = append(rows, indentBuildText(line, "    "))
			}
		}
	}
	launch := b.Destination.AMIID
	if launch == "" {
		launch = "Not created"
	}
	rows = append(rows, buildField(doc.sty, "Launch image", launch))
	if ids := b.Destination.RootSnapshotIDs; len(ids) > 0 {
		rows = append(rows, buildField(doc.sty, "Snapshots", strings.Join(ids, ", ")))
	}
	doc.Section("Diagnostics", strings.Join(rows, "\n"))
	if link != "" {
		doc.AppendBlock("    " + link)
	}
	for _, note := range common.ImageBuildHealthNotes(e, v.Hint) {
		doc.AppendBlock("    " + note)
	}
	if len(logs) > 0 {
		logText := strings.Join(logs, "\n")
		if doc.sty.Enabled() {
			logText = doc.sty.Muted(logText)
		}
		doc.Section("Container startup errors and recent logs", indentBuildText(logText, "    "))
	}
}
