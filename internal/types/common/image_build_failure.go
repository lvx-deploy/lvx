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

package common

import (
	"strconv"
	"strings"
)

const imageBuildHealthCheckNote = "The inference container never became healthy; check CloudWatch task logs for startup errors."

const imageBuildEmbeddingFallbackNote = "Embedding-only models (e.g. BGE) are not compatible with default vLLM serve; try a text-generation model such as Qwen/Qwen2.5-0.5B-Instruct."

// ImageBuildFailureHint carries pipeline context for a failed image build.
// Resolved reports that a pipeline tag was available. Note replaces the generic
// embedding sentence when set. A resolved hint with an empty Note omits that sentence.
type ImageBuildFailureHint struct {
	Resolved bool
	Note     string
}

// ImageBuildFailureSummary returns one bounded reason suitable for plan and
// deploy output using the worker's summary and structured container state.
func ImageBuildFailureSummary(err *StagingError) string {
	if err == nil {
		return "build failed"
	}
	if summary := strings.TrimSpace(err.Summary); summary != "" {
		return boundedImageBuildFailureLine(summary)
	}
	if summary := imageBuildContainerSummary(err.Container); summary != "" {
		return boundedImageBuildFailureLine(summary)
	}
	message := strings.Split(strings.TrimSpace(err.Message), "\n")[0]
	if strings.Contains(strings.ToLower(message), "health check timed out") {
		return "health check timed out"
	}
	message = strings.TrimSuffix(message, " No launch image was created.")
	message = strings.TrimSuffix(message, " No AMI was created.")
	if strings.TrimSpace(message) == "" {
		return "build failed"
	}
	return boundedImageBuildFailureLine(message)
}

// ImageBuildFailureLine is retained for callers that render a compact failure.
func ImageBuildFailureLine(err *StagingError) string {
	if err == nil {
		return ""
	}
	return ImageBuildFailureSummary(err)
}

func boundedImageBuildFailureLine(line string) string {
	line = strings.TrimSpace(strings.Split(line, "\n")[0])
	if len(line) > 120 {
		return line[:117] + "..."
	}
	return line
}

func imageBuildContainerSummary(container *StagingContainerFailure) string {
	if container == nil {
		return ""
	}
	if container.OOMKilled != nil && *container.OOMKilled {
		if container.ExitCode != nil {
			return "inference container was OOM-killed (exit code " + strconv.Itoa(*container.ExitCode) + ")"
		}
		return "inference container was OOM-killed"
	}
	status := strings.ToLower(strings.TrimSpace(container.Status))
	if status != "exited" && status != "dead" {
		return ""
	}
	if container.ExitCode != nil {
		summary := "inference container exited with code " + strconv.Itoa(*container.ExitCode)
		if container.OOMKilled != nil {
			summary += " (OOM-killed: no)"
		}
		return summary
	}
	return "inference container " + status
}

// ImageBuildFailureLogLine returns the persisted attempt link added during AWS
// reconciliation, when the worker snapshot is no longer available.
func ImageBuildFailureLogLine(err *StagingError) string {
	if err == nil {
		return ""
	}
	for _, line := range strings.Split(err.Message, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "CloudWatch logs: ") {
			return line
		}
	}
	return ""
}

func ImageBuildFailureHasDiagnostics(err *StagingError) bool {
	return err != nil && len(err.Diagnostics) > 0
}

// ImageBuildHealthNotes adds pipeline-specific guidance after a health timeout.
func ImageBuildHealthNotes(err *StagingError, hint ImageBuildFailureHint) []string {
	if err == nil || !strings.Contains(strings.ToLower(err.Message), "health check timed out") {
		return nil
	}
	notes := []string{imageBuildHealthCheckNote}
	if note := strings.TrimSpace(hint.Note); note != "" {
		notes = append(notes, note)
	} else if !hint.Resolved {
		notes = append(notes, imageBuildEmbeddingFallbackNote)
	}
	return notes
}
