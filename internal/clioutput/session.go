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
	"context"
	"fmt"
	"io"
	"strings"

	"lvx-deploy/internal/clioutput/styles"
)

// Session is the CLI output surface for an interactive terminal run: catalog messages,
// documents, prompts, styled warn/info lines, and access to the styled stdout writer
// for stream helpers (WriteStream*, progress steps). *ConsolePresenter implements Session.
//
// Commands should use SessionFromContext. Deep call sites use WarnNotice/InfoNotice on context;
// Warnf/Infof are fallbacks inside this package only.
type Session interface {
	Presenter

	Styles() *styles.Styles
	Stdout() io.Writer
	// Block writes text to stdout as one visual block with exactly one blank row before it,
	// however the prior output ended (see BlockWriter.Block).
	Block(text string) error
	Warn(format string, args ...any) error
	Info(format string, args ...any) error
}

// AsSession returns p as Session when p is a *ConsolePresenter.
func AsSession(p Presenter) Session {
	if s, ok := p.(*ConsolePresenter); ok {
		return s
	}
	return nil
}

// SessionFromContext returns the session presenter from ctx, or nil when missing or wrong type.
func SessionFromContext(ctx context.Context) Session {
	return AsSession(FromContext(ctx))
}

// Stdout returns the styled stdout writer used for Write and stream helpers.
func (cp *ConsolePresenter) Stdout() io.Writer {
	return cp.blockWriter()
}

// Block writes text to stdout as one visual block (see BlockWriter.Block).
func (cp *ConsolePresenter) Block(text string) error {
	return cp.blockWriter().Block(text)
}

// blockWriter returns stdout as a BlockWriter, wrapping it when a test swapped in a plain writer.
// All stdout writes go through here so output is tracked from the first write.
func (cp *ConsolePresenter) blockWriter() *BlockWriter {
	if bw, ok := cp.stdout.(*BlockWriter); ok {
		return bw
	}
	bw := NewBlockWriter(cp.stdout)
	cp.stdout = bw
	return bw
}

// stderrBlockWriter returns stderr as a sibling of stdout's BlockWriter (one screen, one record).
func (cp *ConsolePresenter) stderrBlockWriter() *BlockWriter {
	if bw, ok := cp.stderr.(*BlockWriter); ok {
		return bw
	}
	bw := cp.blockWriter().Sibling(cp.stderr)
	cp.stderr = bw
	return bw
}

// PresentBlock writes text on p as one visual block (Session.Block). Presenters without block
// tracking (test mocks) get the text with a trailing section gap instead.
func PresentBlock(p Presenter, text string) error {
	if b, ok := p.(interface{ Block(string) error }); ok {
		return b.Block(text)
	}
	return p.Write(ensureTrailingSectionGap(strings.TrimLeft(text, "\n")))
}

// Warn writes a non-fatal warning to stderr with <!>. Do not include a status mark in format.
func (cp *ConsolePresenter) Warn(format string, args ...any) error {
	return writeWarnLine(cp.stderrBlockWriter(), cp.styles, fmt.Sprintf(format, args...))
}

// Info writes a cyan info line to stdout. Callers often embed arrows or progress markers.
func (cp *ConsolePresenter) Info(format string, args ...any) error {
	return writeInfoLine(cp.blockWriter(), cp.styles, fmt.Sprintf(format, args...))
}

var _ Session = (*ConsolePresenter)(nil)
