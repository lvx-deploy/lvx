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
	"strings"

	"lvx-deploy/internal/clioutput/styles"
)

// StreamWriter pairs a styled stdout sink with the CLI output layer stream helpers.
type StreamWriter struct {
	W   io.Writer
	Sty *styles.Styles
}

// NewStreamWriter returns a StreamWriter over w that tracks output for Block spacing and
// applies color styling when enabled. A *BlockWriter (session stdout) is used as-is.
func NewStreamWriter(w io.Writer, sty *styles.Styles) StreamWriter {
	if sty == nil {
		sty = styles.New(styles.DetectEnabled())
	}
	if bw, ok := w.(*BlockWriter); ok {
		return StreamWriter{W: bw, Sty: sty}
	}
	if sty.Enabled() {
		w = styles.StyledWriter(w, true)
	}
	return StreamWriter{W: NewBlockWriter(w), Sty: sty}
}

// Block writes text as one visual block: exactly one blank row before and after (see
// BlockWriter.Block). Use for section titles and other standalone stream blocks.
func (sw StreamWriter) Block(text string) error {
	if bw, ok := sw.W.(*BlockWriter); ok {
		return bw.Block(text)
	}
	return sw.WriteRaw(ensureTrailingSectionGap(strings.TrimLeft(text, "\n")))
}

// Overlay returns a stream for transient output that is erased by cursor movement before the
// next real write (live footers). Overlay writes do not affect Block spacing.
func (sw StreamWriter) Overlay() StreamWriter {
	if bw, ok := sw.W.(*BlockWriter); ok {
		return StreamWriter{W: bw.Untracked(), Sty: sw.Sty}
	}
	return sw
}

// NewStreamWriterFromSession returns a StreamWriter using Session stdout and styles.
func NewStreamWriterFromSession(s Session) StreamWriter {
	if s == nil {
		return StreamWriter{W: io.Discard, Sty: styles.New(false)}
	}
	return StreamWriter{W: s.Stdout(), Sty: s.Styles()}
}

// WriteRaw writes text as-is (formatted headers, ANSI redraw).
func (sw StreamWriter) WriteRaw(text string) error {
	_, err := io.WriteString(sw.W, text)
	return err
}

// EndBlock ends a block written line by line: the next visible write is separated from it by
// one blank row (see BlockWriter.EndBlock).
func (sw StreamWriter) EndBlock() error {
	if bw, ok := sw.W.(*BlockWriter); ok {
		bw.EndBlock()
		return nil
	}
	return sw.WriteRaw("\n")
}

// WriteLine writes one stream line (no leading newline).
func (sw StreamWriter) WriteLine(line string) error {
	return WriteStreamLine(sw.W, line)
}

// WriteStatus writes a StatusLine outcome line.
func (sw StreamWriter) WriteStatus(kind CheckboxKind, body string) error {
	return WriteStreamStatus(sw.W, sw.Sty, kind, body)
}

// WriteProgressStepRunning writes a bootstrap-style in-flight step line.
func (sw StreamWriter) WriteProgressStepRunning(timestamp, stepName string) error {
	return WriteStreamProgressStepRunning(sw.W, timestamp, stepName)
}

// WriteProgressStepSuccess writes a completed progress step with a success StatusLine body.
func (sw StreamWriter) WriteProgressStepSuccess(timestamp, body string) error {
	return WriteStreamProgressStepSuccess(sw.W, sw.Sty, timestamp, body)
}

// WriteProgressStepDetail writes an indented in-step detail line.
func (sw StreamWriter) WriteProgressStepDetail(message string) error {
	return WriteStreamProgressStepDetail(sw.W, sw.Sty, message)
}
