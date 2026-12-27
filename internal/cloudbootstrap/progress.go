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

package cloudbootstrap

import (
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"lvx-deploy/internal/clioutput"
	"lvx-deploy/internal/clioutput/styles"
)

// ProgressReporter streams bootstrap step lines to the user.
type ProgressReporter interface {
	Begin(projectName, projectID, region, accountID string)
	Section(title string)
	StepRunning(name string)
	StepSuccess(name string)
	StepDetail(message string)
}

// Progress writes deploy-style step lines during cloud bootstrap.
type Progress struct {
	stream     clioutput.StreamWriter
	clock      func() time.Time
	stepStarts map[string]time.Time
}

// NewProgress returns a Progress writer using stdout.
func NewProgress(sty *styles.Styles) *Progress {
	return NewProgressWithWriter(os.Stdout, sty)
}

// NewProgressFromSession returns a Progress writing to the command session stdout.
func NewProgressFromSession(s clioutput.Session) *Progress {
	if s == nil {
		return NewProgress(styles.New(styles.DetectEnabled()))
	}
	return &Progress{
		stream:     clioutput.NewStreamWriterFromSession(s),
		clock:      time.Now,
		stepStarts: make(map[string]time.Time),
	}
}

// NewProgressWithWriter returns a Progress writing to w (useful for tests).
func NewProgressWithWriter(w io.Writer, sty *styles.Styles) *Progress {
	return &Progress{
		stream:     clioutput.NewStreamWriter(w, sty),
		clock:      time.Now,
		stepStarts: make(map[string]time.Time),
	}
}

// Begin marks progress ready for step clioutput. The compact command header is printed by
// WriteBootstrapCommandHeader before Run (so early failures still show project context).
func (p *Progress) Begin(projectName, projectID, region, accountID string) {
	if p == nil {
		return
	}
	_ = projectName
	_ = projectID
	_ = region
	_ = accountID
}

// Section prints a phase heading between step groups (bold default foreground, not cyan).
func (p *Progress) Section(title string) {
	if p == nil {
		return
	}
	_ = p.stream.Block(clioutput.BoldHeading(p.stream.Sty, title))
}

// StepRunning prints an in-flight journal step (imperative label; see clioutput.WriteStreamStepRunning).
func (p *Progress) StepRunning(imperativeLabel string) {
	if p == nil {
		return
	}
	p.stepStarts[imperativeLabel] = p.clock()
	_ = p.stream.WriteProgressStepRunning(p.timestamp(), imperativeLabel)
}

// StepSuccess prints a completed step line with elapsed time when the step was slow enough.
func (p *Progress) StepSuccess(imperativeLabel string) {
	if p == nil {
		return
	}
	dur := time.Duration(0)
	if started, ok := p.stepStarts[imperativeLabel]; ok {
		dur = p.clock().Sub(started)
		delete(p.stepStarts, imperativeLabel)
	}
	if !clioutput.LogProgressStepSuccess(dur) {
		return
	}
	body := fmt.Sprintf("%s  %s", clioutput.StepOutcomeLabel(imperativeLabel), formatProgressElapsed(dur))
	_ = p.stream.WriteProgressStepSuccess(p.timestamp(), body)
}

// StepDetail prints an indented status update while a step is running.
func (p *Progress) StepDetail(message string) {
	if p == nil || strings.TrimSpace(message) == "" {
		return
	}
	_ = p.stream.WriteProgressStepDetail(message)
}

func (p *Progress) timestamp() string {
	return p.clock().Format("15:04:05")
}

func formatProgressElapsed(d time.Duration) string {
	if d < time.Second {
		return fmt.Sprintf("(%dms)", d.Milliseconds())
	}
	return fmt.Sprintf("(%s)", d.Round(time.Second))
}

type noopProgress struct{}

func (noopProgress) Begin(string, string, string, string) {} // projectName, projectID, region, accountID
func (noopProgress) Section(string)                       {}
func (noopProgress) StepRunning(string)                   {}
func (noopProgress) StepSuccess(string)                   {}
func (noopProgress) StepDetail(string)                    {}

func progressReporterOrNoop(p ProgressReporter) ProgressReporter {
	if p == nil {
		return noopProgress{}
	}
	return p
}
