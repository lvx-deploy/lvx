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

package inferencefix

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"lvx-deploy/internal/clioutput"
	"lvx-deploy/internal/inferencepolicy"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
	"lvx-deploy/internal/validation"
	"lvx-deploy/internal/version"
)

const (
	unclassifiedStartup = "unclassified_container_startup"
	unclassifiedExit    = "unclassified_container_exit"
	unclassifiedHealth  = "unclassified_health_timeout"
)

func unclassifiedStartupReason(e *common.StagingError) string {
	if e == nil {
		return ""
	}
	switch e.Code {
	case "image_build.container_startup_failed":
		return unclassifiedStartup
	case "image_build.container_exited":
		return unclassifiedExit
	case "image_build.health_timeout":
		return unclassifiedHealth
	default:
		return ""
	}
}

func startupSymptom(reason string) string {
	switch reason {
	case unclassifiedStartup:
		return "The inference container failed during startup."
	case unclassifiedExit:
		return "The inference container exited before becoming healthy."
	case unclassifiedHealth:
		return "The inference container did not become healthy before the timeout."
	default:
		return ""
	}
}

// Diagnose reads local state only. Redirected output and CI always get the minimal prompt.
func Diagnose(ctx context.Context, si state.Image, img *plan.Image) error {
	if si.Status != state.ImageStatusError || si.Build.Status != common.StagingTaskStatusFailed {
		return errors.New("This image has no recorded failed build to diagnose")
	}
	return writeDiagnosis(ctx, si, img, CanPrompt())
}

func writeDiagnosis(ctx context.Context, si state.Image, img *plan.Image, interactive bool) error {
	report := diagnosis(si, img)
	presenter := clioutput.FromContext(ctx)
	if interactive && ctx.Err() == nil {
		detailed := report
		if img != nil && matchingAttempt(si, *img) {
			source := img.Resolved.Model.Source
			if shareableModel(source.HFRepoID(), source.HFRevision()) {
				detailed.Model = source.HFRepoID() + " @ " + source.HFRevision()
			}
		}
		detailed.Build = buildDetailsForPrompt(si.Build.Inputs, true)
		detailed.Build.Runtime = report.Build.Runtime
		detailed.ErrorExcerpt = errorExcerpt(si.Build.Error)
		if detailed != report && presenter.ConfirmWithDialog(clioutput.ConfirmDialog{
			Question:        "Include model details, runtime argument values and a sanitized error excerpt in the troubleshooting prompt?",
			WarningSections: []string{"These details may identify private models or contain sensitive information. Review before sharing. Nothing is sent."},
			DefaultYes:      true,
		}) {
			report = detailed
		}
	}
	return presenter.Write(clioutput.FormatImageDiagnosis(report))
}

func diagnosis(si state.Image, img *plan.Image) clioutput.ImageDiagnosis {
	b := si.Build
	report := clioutput.ImageDiagnosis{
		Symptom: "The image build failed.",
		Build:   buildDetailsForPrompt(b.Inputs, false),
		Blocked: (clioutput.ImageBuildFailureView{State: si, Image: img}).RetryBlocker(),
	}
	if report.Blocked == "" {
		switch {
		case img == nil || img.Resolved == nil:
			report.Blocked = "The current image configuration is unavailable. Review lvx plan before retrying."
		case b.Inputs != nil && !matchingAttempt(si, *img):
			report.Blocked = "The saved attempt and current plan differ. Review lvx plan before retrying."
		}
	}
	reason := inferencepolicy.BuildFailure(b.Error)
	if reason == "" {
		if symptom := startupSymptom(unclassifiedStartupReason(b.Error)); symptom != "" {
			report.Symptom = symptom
		}
	} else {
		report.Classification = failureLabel(reason)
	}
	if b.Error != nil && b.Error.Container != nil {
		c := b.Error.Container
		switch c.Status {
		case "created", "running", "paused", "restarting", "removing", "exited", "dead":
			report.ContainerStatus = c.Status
		}
		if c.ExitCode != nil && *c.ExitCode >= 0 && *c.ExitCode <= 255 {
			report.ExitCode = strconv.Itoa(*c.ExitCode)
		}
		if c.OOMKilled != nil {
			report.OOMKilled = "no"
			if *c.OOMKilled {
				report.OOMKilled = "yes"
			}
		}
	}
	if img != nil && matchingAttempt(si, *img) {
		report.Build.Runtime = runtimeLabel(img.Resolved.Runtime.Tag)
		report.GPU = gpuLabel(img.Resolved.GPU, b.Inputs.InstanceType)
	}
	return report
}

func matchingAttempt(si state.Image, img plan.Image) bool {
	in := si.Build.Inputs
	if in == nil || img.ID != si.ID || img.ModelID != si.ModelID || img.InstanceType != si.InstanceType ||
		si.Build.Destination.Fingerprint != in.Fingerprint || validation.ImageInference(img) != nil {
		return false
	}
	actual := Inputs(img, in.Attempt)
	return actual != nil && actual.Identity == in.Identity && actual.Fingerprint == in.Fingerprint &&
		actual.InstanceType == in.InstanceType && maps.Equal(actual.RuntimeArgs, in.RuntimeArgs)
}

func gpuLabel(gpu *plan.ImageGPU, instance string) string {
	if gpu == nil || gpu.InstanceType != instance || !publicInstance.MatchString(instance) ||
		gpu.Count < 1 || gpu.MemoryMiB < 1 {
		return ""
	}
	switch gpu.Model {
	case "A10G", "A100", "H100", "H200", "L4", "L40S", "T4", "V100", "B200", "B300":
		return fmt.Sprintf("%d × NVIDIA %s, %d MiB per GPU", gpu.Count, gpu.Model, gpu.MemoryMiB)
	default:
		return ""
	}
}

func buildDetailsForPrompt(in *state.ImageBuildInputs, includeValues bool) clioutput.ImageBuildDetails {
	var details clioutput.ImageBuildDetails
	if in == nil {
		return details
	}
	details.Instance = instanceLabel(in.InstanceType)
	if validation.Inference(plan.ImageInference{RuntimeArgs: in.RuntimeArgs}) == nil {
		details.Arguments = "runtime defaults"
		if len(in.RuntimeArgs) > 0 {
			var options []string
			for _, name := range slices.Sorted(maps.Keys(in.RuntimeArgs)) {
				option := "--" + name
				if value := in.RuntimeArgs[name]; value != "" {
					if includeValues && safeOptionValue(name, value) {
						option += " " + value
					} else {
						option += " [add sanitized value]"
					}
				}
				options = append(options, option)
			}
			details.Arguments = strings.Join(options, " ")
		}
	}
	return details
}

func currentVersion() string {
	v := version.GetInfo().Version
	if v == "0.0.0-dev" || publicVersion.MatchString(v) {
		return v
	}
	return "Unknown"
}
