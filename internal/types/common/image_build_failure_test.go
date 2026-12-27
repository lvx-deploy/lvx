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
	"strings"
	"testing"
)

func TestImageBuildHealthNotes(t *testing.T) {
	notes := ImageBuildHealthNotes(&StagingError{Message: "health check timed out at http://127.0.0.1:8000/health"}, ImageBuildFailureHint{})
	if len(notes) != 2 {
		t.Fatalf("notes = %#v", notes)
	}
	if !strings.Contains(notes[0], "CloudWatch") {
		t.Fatalf("notes = %#v", notes)
	}
	if !strings.Contains(notes[1], "Qwen") {
		t.Fatalf("notes = %#v", notes)
	}
}

func TestImageBuildHealthNotesPipelineNote(t *testing.T) {
	hint := ImageBuildFailureHint{Resolved: true, Note: "Hugging Face pipeline text-to-video is outside the LVX Deploy v0.1 scope."}
	notes := ImageBuildHealthNotes(&StagingError{Message: "health check timed out"}, hint)
	if len(notes) != 2 || !strings.Contains(notes[1], "outside the LVX Deploy v0.1 scope") {
		t.Fatalf("notes = %#v", notes)
	}
	if strings.Contains(notes[1], "Embedding-only") {
		t.Fatalf("notes = %#v", notes)
	}
}

func TestImageBuildHealthNotesSuitedOmitsEmbedding(t *testing.T) {
	notes := ImageBuildHealthNotes(&StagingError{Message: "health check timed out"}, ImageBuildFailureHint{Resolved: true})
	if len(notes) != 1 || !strings.Contains(notes[0], "CloudWatch") {
		t.Fatalf("notes = %#v", notes)
	}
}

func TestImageBuildFailureLineTruncates(t *testing.T) {
	long := strings.Repeat("x", 150)
	line := ImageBuildFailureLine(&StagingError{Message: long})
	if len(line) != 120 {
		t.Fatalf("len = %d", len(line))
	}
}

func TestImageBuildFailureSummaryStructuredContainer(t *testing.T) {
	exitCode := 137
	oomKilled := true
	err := &StagingError{
		Code:    "image_build.container_oom",
		Message: "inference container stopped before becoming healthy No launch image was created.",
		Container: &StagingContainerFailure{
			Status:    "exited",
			ExitCode:  &exitCode,
			OOMKilled: &oomKilled,
		},
		Diagnostics: []string{"raw traceback"},
	}
	if got := ImageBuildFailureSummary(err); got != "inference container was OOM-killed (exit code 137)" {
		t.Fatalf("summary = %q", got)
	}

	err.Summary = "Worker supplied cause"
	if got := ImageBuildFailureSummary(err); got != "Worker supplied cause" {
		t.Fatalf("worker summary = %q", got)
	}
}

func TestImageBuildHealthNotesWithoutTimeout(t *testing.T) {
	for _, err := range []*StagingError{nil, {Message: "docker pull failed"}} {
		if notes := ImageBuildHealthNotes(err, ImageBuildFailureHint{}); len(notes) != 0 {
			t.Fatalf("unexpected health notes: %#v", notes)
		}
	}
}
