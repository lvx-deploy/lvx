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

package render

import (
	"fmt"

	"lvx-deploy/internal/clioutput"
)

// Stream spacing for deploy output: use renderer_stream.go helpers and
// renderer_spacing.go follow-up rules - not direct fmt.F*(*r.out) (see internal/clioutput/enforce_test.go).

// deleteComponentHeading formats an h2 using a title-cased kind and the original component label.
func deleteComponentHeading(kind, name, id string) string {
	return fmt.Sprintf("Deleting %s: %s", kind, componentDisplayLabel(name, id))
}

func componentDisplayLabel(name, id string) string {
	if name == "" {
		return id
	}
	if id == "" {
		return name
	}
	return fmt.Sprintf("%s (%s)", name, id)
}

func (r *Renderer) printSectionHeading(text string) {
	if r.firstPhaseAfterSession {
		r.firstPhaseAfterSession = false
	}
	r.pauseDeployFooter()
	r.printDeployPhaseTitle(text)
	r.resumeDeployFooter()
}

// printPhaseHeadingForWatch prints an h2 phase title via printDeployPhaseTitle (BlockWriter spacing).
func (r *Renderer) printPhaseHeadingForWatch(text string) {
	if r.firstPhaseAfterSession {
		r.firstPhaseAfterSession = false
	}
	r.pauseDeployFooter()
	r.printDeployPhaseTitle(text)
	r.watchHeadingFooterHold++
}

func (r *Renderer) printDeploySessionHeading(text string) {
	r.pauseDeployFooter()
	r.printDeploySessionTitle(text)
	r.resumeDeployFooter()
}

func (r *Renderer) printHintLine(text string) {
	r.pauseDeployFooter()
	r.printIndentedStreamLine(text)
	r.resumeDeployFooter()
}

// printGuidanceLine prints cyan guidance without a status glyph (neutral informational copy).
func (r *Renderer) printGuidanceLine(text string) {
	r.pauseDeployFooter()
	r.printStreamInfoLine(text)
	r.resumeDeployFooter()
}

// printGuidanceLeadIn completes section spacing on prior stream output, then prints cyan guidance.
func (r *Renderer) printGuidanceLeadIn(text string) {
	r.pauseDeployFooter()
	r.endStreamBlock()
	r.printStreamInfoLine(text)
	r.resumeDeployFooter()
}

func (r *Renderer) printTimestampLog(ts, body string) {
	r.printStepLogLine(ts, body)
}

func (r *Renderer) printStepLogLine(ts, body string) {
	r.pauseDeployFooter()
	r.printTimestampStreamLine(ts, body)
	r.resumeDeployFooter()
}

func (r *Renderer) printWatchNotice(kind clioutput.CheckboxKind, headline string, hints ...string) {
	r.printWatchBlockWithSectionEnd(kind, headline, hints...)
}

// printStagingWatchDetachedNotice is shown when the user detaches during staging/image build watch.
func (r *Renderer) printStagingWatchDetachedNotice(hints ...string) {
	if len(hints) == 0 {
		return
	}
	for i, hint := range hints {
		if i == len(hints)-1 {
			r.printWatchStreamFollowUp(clioutput.CheckboxInfo, hint)
		} else {
			r.printStreamInfoLine(hint)
		}
	}
}
