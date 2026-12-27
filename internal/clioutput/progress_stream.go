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
	"io"
	"time"

	"lvx-deploy/internal/clioutput/styles"
)

const progressStreamDetailIndent = StreamSubphaseIndent

// ProgressStepSuccessLogThreshold suppresses per-step [✓] lines when work finishes at
// or below this duration (deploy journal and bootstrap progress share this rule).
const ProgressStepSuccessLogThreshold = 5 * time.Second

// LogProgressStepSuccess reports whether a completed progress step should emit a success line.
func LogProgressStepSuccess(elapsed time.Duration) bool {
	return elapsed > ProgressStepSuccessLogThreshold
}

// WriteStreamProgressStepRunning writes an in-flight journal step (see WriteStreamStepRunning).
func WriteStreamProgressStepRunning(w io.Writer, timestamp, imperativeLabel string) error {
	return WriteStreamStepRunning(w, timestamp, imperativeLabel)
}

// WriteStreamProgressStepSuccess writes a completed journal step with a success StatusLine body.
func WriteStreamProgressStepSuccess(w io.Writer, sty *styles.Styles, timestamp, body string) error {
	return WriteStreamStepSuccess(w, sty, timestamp, body)
}

// WriteStreamProgressStepDetail writes an indented in-step detail line (e.g. bootstrap no-op update note).
func WriteStreamProgressStepDetail(w io.Writer, sty *styles.Styles, message string) error {
	line := progressStreamDetailIndent + DeploySubphaseHeading(sty, message)
	return WriteStreamLine(w, line)
}
