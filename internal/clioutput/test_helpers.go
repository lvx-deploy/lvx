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
	"bytes"
	"io"
	"sync"

	"lvx-deploy/internal/clioutput/styles"
)

// NewTestConsolePresenter returns a ConsolePresenter writing to the given buffers (tests and cross-package notice routing).
func NewTestConsolePresenter(stdout, stderr io.Writer) *ConsolePresenter {
	if stdout == nil {
		stdout = io.Discard
	}
	if stderr == nil {
		stderr = io.Discard
	}
	bw := NewBlockWriter(stdout)
	return &ConsolePresenter{
		stdout: bw,
		stderr: bw.Sibling(stderr),
		styles: styles.New(false),
	}
}

// MockPresenter is a test implementation of Presenter that records all calls
type MockPresenter struct {
	Messages      []Message
	Writes        []string
	StderrWrites  []string
	TableOutputs  []TableOutput
	Confirmations []string
	Prompts       []string
	PromptedTexts []string

	// Configure behavior
	ConfirmResponse    bool
	PromptResponse     string
	PromptRequiredResp string

	mu sync.Mutex
}

// TableOutput represents a recorded table output
type TableOutput struct {
	Headers []string
	Rows    [][]string
}

// NewMockPresenter creates a new mock presenter
func NewMockPresenter() *MockPresenter {
	return &MockPresenter{
		Messages:      make([]Message, 0),
		Writes:        make([]string, 0),
		StderrWrites:  make([]string, 0),
		TableOutputs:  make([]TableOutput, 0),
		Confirmations: make([]string, 0),
		Prompts:       make([]string, 0),
		PromptedTexts: make([]string, 0),

		ConfirmResponse:    true,
		PromptResponse:     "test",
		PromptRequiredResp: "test",
	}
}

// Message records a message output
func (mp *MockPresenter) Message(msg Message) error {
	mp.mu.Lock()
	defer mp.mu.Unlock()
	mp.Messages = append(mp.Messages, msg)
	return nil
}

// Write records a text output
func (mp *MockPresenter) Write(text string) error {
	mp.mu.Lock()
	defer mp.mu.Unlock()
	mp.Writes = append(mp.Writes, text)
	return nil
}

// WriteStderr records a stderr text output
func (mp *MockPresenter) WriteStderr(text string) error {
	mp.mu.Lock()
	defer mp.mu.Unlock()
	mp.StderrWrites = append(mp.StderrWrites, text)
	return nil
}

// WriteTable records a table output
func (mp *MockPresenter) WriteTable(data ...any) error {
	mp.mu.Lock()
	defer mp.mu.Unlock()
	if len(data) == 2 {
		headers, ok1 := data[0].([]string)
		rows, ok2 := data[1].([][]string)
		if ok1 && ok2 {
			mp.TableOutputs = append(mp.TableOutputs, TableOutput{
				Headers: headers,
				Rows:    rows,
			})
		}
	}
	return nil
}

// Confirm records a confirmation prompt and returns the configured response
func (mp *MockPresenter) Confirm(prompt string) bool {
	mp.mu.Lock()
	defer mp.mu.Unlock()
	mp.Confirmations = append(mp.Confirmations, prompt)
	return mp.ConfirmResponse
}

// ConfirmWithDialog records a warning confirmation and returns the configured response.
func (mp *MockPresenter) ConfirmWithDialog(dialog ConfirmDialog) bool {
	mp.mu.Lock()
	defer mp.mu.Unlock()
	mp.Confirmations = append(mp.Confirmations, dialog.formattedWarning(nil)+"\n---\n"+dialog.Question)
	return mp.ConfirmResponse
}

// ConfirmWithWarning records a warning confirmation and returns the configured response.
func (mp *MockPresenter) ConfirmWithWarning(warning, question string) bool {
	return mp.ConfirmWithDialog(NewConfirmDialog(question, warning))
}

// Prompt records a prompt and returns the configured response
func (mp *MockPresenter) Prompt(prompt string) string {
	mp.mu.Lock()
	defer mp.mu.Unlock()
	mp.Prompts = append(mp.Prompts, prompt)
	return mp.PromptResponse
}

// PromptRequired records a required prompt and returns the configured response
func (mp *MockPresenter) PromptRequired(prompt string) string {
	mp.mu.Lock()
	defer mp.mu.Unlock()
	mp.PromptedTexts = append(mp.PromptedTexts, prompt)
	return mp.PromptRequiredResp
}

// GetMessages returns recorded messages of a specific level
func (mp *MockPresenter) GetMessages(level MessageLevel) []Message {
	mp.mu.Lock()
	defer mp.mu.Unlock()
	var result []Message
	for _, msg := range mp.Messages {
		if msg.Level == level {
			result = append(result, msg)
		}
	}
	return result
}

// GetMessageCodes returns codes of recorded messages
func (mp *MockPresenter) GetMessageCodes() []string {
	mp.mu.Lock()
	defer mp.mu.Unlock()
	codes := make([]string, len(mp.Messages))
	for i, msg := range mp.Messages {
		codes[i] = msg.Code
	}
	return codes
}

// BufferingPresenter wraps a presenter and captures output to buffers
type BufferingPresenter struct {
	Presenter Presenter
	stdout    *bytes.Buffer
	stderr    *bytes.Buffer
}

// NewBufferingPresenter wraps a presenter with output buffering
func NewBufferingPresenter(presenter Presenter) *BufferingPresenter {
	return &BufferingPresenter{
		Presenter: presenter,
		stdout:    &bytes.Buffer{},
		stderr:    &bytes.Buffer{},
	}
}

// Message passes through to wrapped presenter
func (bp *BufferingPresenter) Message(msg Message) error {
	return bp.Presenter.Message(msg)
}

// Write passes through to wrapped presenter
func (bp *BufferingPresenter) Write(text string) error {
	bp.stdout.WriteString(text)
	return bp.Presenter.Write(text)
}

// WriteStderr passes through to wrapped presenter and captures to stderr buffer
func (bp *BufferingPresenter) WriteStderr(text string) error {
	bp.stderr.WriteString(text)
	return bp.Presenter.WriteStderr(text)
}

// WriteTable passes through to wrapped presenter
func (bp *BufferingPresenter) WriteTable(data ...any) error {
	return bp.Presenter.WriteTable(data...)
}

// Confirm passes through to wrapped presenter
func (bp *BufferingPresenter) Confirm(prompt string) bool {
	return bp.Presenter.Confirm(prompt)
}

// ConfirmWithDialog passes through to wrapped presenter
func (bp *BufferingPresenter) ConfirmWithDialog(dialog ConfirmDialog) bool {
	return bp.Presenter.ConfirmWithDialog(dialog)
}

// ConfirmWithWarning passes through to wrapped presenter
func (bp *BufferingPresenter) ConfirmWithWarning(warning, question string) bool {
	return bp.Presenter.ConfirmWithWarning(warning, question)
}

// Prompt passes through to wrapped presenter
func (bp *BufferingPresenter) Prompt(prompt string) string {
	return bp.Presenter.Prompt(prompt)
}

// PromptRequired passes through to wrapped presenter
func (bp *BufferingPresenter) PromptRequired(prompt string) string {
	return bp.Presenter.PromptRequired(prompt)
}

// Stdout returns the buffered stdout
func (bp *BufferingPresenter) Stdout() string {
	return bp.stdout.String()
}

// Stderr returns the buffered stderr
func (bp *BufferingPresenter) Stderr() string {
	return bp.stderr.String()
}

// NullPresenter is a no-op presenter useful for testing
type NullPresenter struct{}

// NewNullPresenter creates a null presenter that discards all output
func NewNullPresenter() *NullPresenter {
	return &NullPresenter{}
}

// Message is a no-op
func (np *NullPresenter) Message(msg Message) error {
	return nil
}

// Write is a no-op
func (np *NullPresenter) Write(text string) error {
	return nil
}

// WriteStderr is a no-op
func (np *NullPresenter) WriteStderr(text string) error {
	return nil
}

// WriteTable is a no-op
func (np *NullPresenter) WriteTable(data ...any) error {
	return nil
}

// Confirm always returns true
func (np *NullPresenter) Confirm(prompt string) bool {
	return true
}

// ConfirmWithDialog always returns true
func (np *NullPresenter) ConfirmWithDialog(dialog ConfirmDialog) bool {
	return true
}

// ConfirmWithWarning always returns true
func (np *NullPresenter) ConfirmWithWarning(warning, question string) bool {
	return true
}

// Prompt returns empty string
func (np *NullPresenter) Prompt(prompt string) string {
	return ""
}

// PromptRequired returns empty string
func (np *NullPresenter) PromptRequired(prompt string) string {
	return ""
}
