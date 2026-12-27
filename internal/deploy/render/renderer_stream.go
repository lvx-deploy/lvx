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
	"io"
	"strings"

	"lvx-deploy/internal/clioutput"
	"lvx-deploy/internal/clioutput/styles"
)

// endStreamBlock ends the block written so far: the next stream output is separated from it by
// one blank row.
func (r *Renderer) endStreamBlock() {
	_ = r.stream.EndBlock()
}

func (r *Renderer) writeStream(text string) {
	_ = r.stream.WriteRaw(text)
}

func (r *Renderer) printStreamLine(line string) {
	_ = r.stream.WriteLine(line)
}

func (r *Renderer) printStreamStatus(kind clioutput.CheckboxKind, body string) {
	_ = r.stream.WriteStatus(kind, body)
}

// printStreamStatusEnd writes an outcome line that ends the current block.
func (r *Renderer) printStreamStatusEnd(kind clioutput.CheckboxKind, body string) {
	r.printStreamStatus(kind, body)
	r.endStreamBlock()
}

func (r *Renderer) printDeployPhaseTitle(text string) {
	if text = strings.TrimSpace(text); text != "" {
		_ = r.stream.Block(clioutput.DeployPhaseHeading(r.sty, text))
	}
}

func (r *Renderer) printDeploySessionTitle(text string) {
	if text = strings.TrimSpace(text); text != "" {
		_ = r.stream.Block(clioutput.DeploySessionHeading(r.sty, text))
	}
}

func (r *Renderer) printDeploySubphaseTitle(text string) {
	if text = strings.TrimSpace(text); text != "" {
		r.pauseDeployFooter()
		_ = r.stream.Block(clioutput.DeploySubphaseHeading(r.sty, text))
		r.resumeDeployFooter()
	}
}

func (r *Renderer) printStreamInfoLine(line string) {
	r.printStreamLine(clioutput.InfoLine(r.sty, line))
}

func (r *Renderer) printStreamStatusLine(kind clioutput.CheckboxKind, body string) {
	r.printStreamLine(clioutput.StatusLine(r.sty, kind, body))
}

func (r *Renderer) printIndentedStreamLine(line string) {
	r.printStreamLine(clioutput.StreamSubphaseIndent + line)
}

func (r *Renderer) printTimestampStreamLine(ts, body string) {
	r.printStreamLine(clioutput.FormatStreamTimestampLine(ts, body))
}

// printStreamDoubleBreakLine writes one line followed by a blank row (stream spacing).
func (r *Renderer) printStreamDoubleBreakLine(line string) {
	r.writeStream(clioutput.FormatStreamLine(line) + "\n")
}

// printIndentedStreamStatus writes a StatusLine indented for nested staging/build rows.
func (r *Renderer) printIndentedStreamStatus(kind clioutput.CheckboxKind, body string) {
	r.printStreamLine("  " + clioutput.StatusLine(r.sty, kind, body))
}

// printStreamTransitionLine writes a preformatted watch transition line (includes trailing newline).
func (r *Renderer) printStreamTransitionLine(line string) {
	r.writeStream(line)
}

// printTerminalClearUp clears n terminal lines above the cursor (live deploy footer redraw).
func (r *Renderer) printTerminalClearUp(n int) {
	if n <= 0 || !r.liveFooter {
		return
	}
	_ = r.stream.Overlay().WriteRaw(fmt.Sprintf("\x1b[%dA\x1b[J", n))
}

// writeStreamErrorNameDetail writes a failed task/build line to any stream sink (usually r.out).
func writeStreamErrorNameDetail(w io.Writer, sty *styles.Styles, name, detail string) {
	_ = clioutput.WriteStreamLine(w, fmt.Sprintf("%s: %s", clioutput.ErrorLine(sty, name), detail))
}

// writeStreamIndentedLine writes an indented stream line to any stream sink.
func writeStreamIndentedLine(w io.Writer, line string) {
	_ = clioutput.WriteStreamLine(w, clioutput.StreamSubphaseIndent+line)
}
