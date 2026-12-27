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
	"sync"
)

// BlockWriter wraps a terminal stream and tracks how many newlines the visible output
// currently ends with, so Block can place exactly one blank row between blocks no matter
// how the prior output ended. A block is separated on both sides: the first visible Write
// after a Block also gets one blank row before it. Otherwise writes pass through unchanged.
//
// Writers created with Sibling share one record: stdout and stderr land on the same screen.
type BlockWriter struct {
	w     io.Writer
	state *blockState
}

type blockState struct {
	mu         sync.Mutex
	written    bool
	trailing   int
	pendingGap bool
}

// NewBlockWriter returns a BlockWriter over w with no prior output recorded.
func NewBlockWriter(w io.Writer) *BlockWriter {
	return &BlockWriter{w: w, state: &blockState{}}
}

// Sibling returns a BlockWriter over w that shares this writer's output record.
func (bw *BlockWriter) Sibling(w io.Writer) *BlockWriter {
	return &BlockWriter{w: w, state: bw.state}
}

// Write passes p through and records how the output now ends. When p follows a Block and
// contains visible text, the blank row that closes the block is written first.
func (bw *BlockWriter) Write(p []byte) (int, error) {
	bw.state.mu.Lock()
	defer bw.state.mu.Unlock()
	if bw.state.pendingGap && strings.Trim(string(p), "\n") != "" {
		bw.state.pendingGap = false
		lead := len(p) - len(strings.TrimLeft(string(p), "\n"))
		if missing := 2 - bw.state.trailing - lead; missing > 0 {
			if _, err := bw.writeLocked([]byte(strings.Repeat("\n", missing))); err != nil {
				return 0, err
			}
		}
	}
	return bw.writeLocked(p)
}

// Untracked returns a writer to the same stream that bypasses the output record, for transient
// overlays erased by cursor movement (the live deploy footer). Overlay output must be fully
// cleared before the next tracked write.
func (bw *BlockWriter) Untracked() io.Writer {
	return untrackedWriter{bw}
}

type untrackedWriter struct{ bw *BlockWriter }

func (u untrackedWriter) Write(p []byte) (int, error) {
	u.bw.state.mu.Lock()
	defer u.bw.state.mu.Unlock()
	return u.bw.w.Write(p)
}

func (bw *BlockWriter) writeLocked(p []byte) (int, error) {
	n, err := bw.w.Write(p)
	bw.state.record(p[:n])
	return n, err
}

// Block writes text as one visual block: exactly one blank row before it (none when it is
// the first output) and a single trailing newline. Leading and trailing newlines in text are
// ignored so callers cannot stack or drop blank rows. Empty text writes nothing.
func (bw *BlockWriter) Block(text string) error {
	return bw.block(text, "\n")
}

// Prompt writes text as a block left open on its line for the user's answer (an interactive
// confirm prompt). Output after the answer is separated from the prompt like any block.
func (bw *BlockWriter) Prompt(text string) error {
	return bw.block(text, "")
}

func (bw *BlockWriter) block(text, end string) error {
	text = strings.Trim(text, "\n")
	if text == "" {
		return nil
	}
	bw.state.mu.Lock()
	defer bw.state.mu.Unlock()
	if gap := bw.state.gapBeforeBlock(); gap != "" {
		if _, err := bw.writeLocked([]byte(gap)); err != nil {
			return err
		}
	}
	_, err := bw.writeLocked([]byte(text + end))
	bw.state.pendingGap = true
	return err
}

// EndBlock marks the output so far as a finished block, so the next visible write is separated
// from it by one blank row (as after Block). Use when a block was written line by line.
func (bw *BlockWriter) EndBlock() {
	bw.state.mu.Lock()
	defer bw.state.mu.Unlock()
	if bw.state.written && bw.state.trailing < 2 {
		bw.state.pendingGap = true
	}
}

// EchoedNewline records a newline the terminal displayed without it being written, such as
// the user's Enter after an interactive prompt.
func (bw *BlockWriter) EchoedNewline() {
	bw.state.mu.Lock()
	defer bw.state.mu.Unlock()
	bw.state.record([]byte("\n"))
}

func (s *blockState) record(p []byte) {
	if len(p) == 0 {
		return
	}
	s.written = true
	n := len(p) - len(strings.TrimRight(string(p), "\n"))
	if n == len(p) {
		s.trailing += n
	} else {
		s.trailing = n
	}
	if s.trailing >= 2 {
		s.pendingGap = false
	}
}

func (s *blockState) gapBeforeBlock() string {
	if !s.written {
		return ""
	}
	switch s.trailing {
	case 0:
		return "\n\n"
	case 1:
		return "\n"
	default:
		return ""
	}
}
