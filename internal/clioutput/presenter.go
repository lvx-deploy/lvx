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
	"bufio"
	"fmt"
	"io"
	"os"
	"reflect"
	"strings"

	"lvx-deploy/internal/clioutput/styles"

	"github.com/mattn/go-isatty"
)

// Presenter defines the interface for outputting messages and data
type Presenter interface {
	// Message outputs a structured message
	Message(msg Message) error

	// Write outputs raw text (useful for unstructured output)
	Write(text string) error

	// WriteStderr outputs raw text to stderr
	WriteStderr(text string) error

	// WriteTable outputs tabular data
	// Can accept either (headers, rows) or a slice of structs
	WriteTable(data ...any) error

	// Confirm prompts the user for confirmation (y/n)
	Confirm(prompt string) bool

	// ConfirmWithDialog prints optional warning section(s), then prompts on question at column 0.
	ConfirmWithDialog(dialog ConfirmDialog) bool

	// ConfirmWithWarning prints an optional warning notice, then prompts on question at column 0.
	ConfirmWithWarning(warning, question string) bool

	// Prompt asks the user for text input
	Prompt(prompt string) string

	// PromptRequired asks for input and requires a non-empty response
	PromptRequired(prompt string) string
}

// ConsolePresenter outputs to stdout/stderr with color support
type ConsolePresenter struct {
	stdout io.Writer
	stderr io.Writer
	styles *styles.Styles
}

// NewConsolePresenter creates a new console presenter with color support
func NewConsolePresenter() *ConsolePresenter {
	enabled := styles.DetectEnabled()
	stdout := NewBlockWriter(styles.StyledWriter(os.Stdout, enabled))
	return &ConsolePresenter{
		stdout: stdout,
		stderr: stdout.Sibling(styles.StyledWriter(os.Stderr, enabled)),
		styles: styles.New(enabled),
	}
}

// DisableColors disables color output
func (cp *ConsolePresenter) DisableColors() {
	cp.styles.Disable()
}

// Styles returns the Lip Gloss style kit used by this presenter.
func (cp *ConsolePresenter) Styles() *styles.Styles {
	return cp.styles
}

// Message outputs a structured message as one block on the appropriate stream.
func (cp *ConsolePresenter) Message(msg Message) error {
	if msg.Level == LevelError {
		return cp.stderrBlockWriter().Block(cp.formatMessageBody(msg))
	}
	return cp.Block(cp.formatMessageBody(msg))
}

// MessageBlock outputs multiple structured messages as one visual block. Use it
// when a command must report every related issue together so the user can fix
// the complete set in one pass.
func (cp *ConsolePresenter) MessageBlock(messages []Message) error {
	if len(messages) == 0 {
		return nil
	}
	bodies := make([]string, 0, len(messages))
	hasError := false
	for _, message := range messages {
		body := strings.TrimSpace(cp.formatMessageBody(message))
		if body == "" {
			continue
		}
		bodies = append(bodies, body)
		hasError = hasError || message.Level == LevelError
	}
	if len(bodies) == 0 {
		return nil
	}
	body := strings.Join(bodies, "\n\n")
	if hasError {
		return cp.stderrBlockWriter().Block(body)
	}
	return cp.Block(body)
}

// formatMessage formats a message as it appears in a document: body plus trailing section gap.
// Message itself writes the body as a Block.
func (cp *ConsolePresenter) formatMessage(msg Message) string {
	body := cp.formatMessageBody(msg)
	return body + "\n\n"
}

// formatMessageBody styles a message for console output. Console text uses status marks
// ([✓]/[✗]/<!>/…); Title is omitted (JSON/YAML presenters still include Title). Details
// leading/trailing newlines are trimmed so catalog strings do not stack blanks.
func (cp *ConsolePresenter) formatMessageBody(msg Message) string {
	details := strings.Trim(msg.Details, "\n")
	if msg.Level == LevelInfo {
		return cp.styles.Info(details)
	}
	return StatusLine(cp.styles, CheckboxForLevel(msg.Level), details)
}

// Write outputs raw text to stdout
func (cp *ConsolePresenter) Write(text string) error {
	_, err := fmt.Fprint(cp.blockWriter(), text)
	return err
}

// WriteStderr outputs raw text to stderr
func (cp *ConsolePresenter) WriteStderr(text string) error {
	_, err := fmt.Fprint(cp.stderrBlockWriter(), text)
	return err
}

// WriteTable outputs tabular data to stdout using lipgloss/table.
// Can accept either (headers []string, rows [][]string) or ([]structs)
func (cp *ConsolePresenter) WriteTable(data ...any) error {
	// Handle struct slices
	if len(data) == 1 {
		structData := data[0]
		structType := reflect.TypeOf(structData)
		if structType == nil {
			return nil
		}

		if structType.Kind() == reflect.Slice || (structType.Kind() == reflect.Ptr && structType.Elem().Kind() == reflect.Slice) {
			builder := NewTableBuilder(structType)
			rows, err := builder.BuildRows(structData)
			if err != nil {
				return err
			}

			// Print table even if empty (shows headers)
			if len(builder.columns) == 0 {
				return nil
			}

			return cp.Block(renderConsoleTable(cp.styles, builder.Header(), rows))
		}
	}

	if len(data) == 2 {
		headers, ok1 := data[0].([]string)
		rows, ok2 := data[1].([][]string)
		if !ok1 || !ok2 {
			return nil
		}

		if len(headers) == 0 {
			return nil
		}

		return cp.Block(renderConsoleTable(cp.styles, headers, rows))
	}

	return nil
}

// PresentOperationCancelled writes a neutral status line after the user declines a confirm prompt.
// Not a catalog Message - no level glyph or semantic color.
func PresentOperationCancelled(p Presenter) error {
	return PresentBlock(p, "Operation cancelled")
}

// Confirm prompts the user for a yes/no confirmation
func (cp *ConsolePresenter) Confirm(prompt string) bool {
	return cp.confirmYesNo(prompt, false)
}

// ConfirmWithDialog prints warning section(s) (when any), then the standard confirm line.
func (cp *ConsolePresenter) ConfirmWithDialog(dialog ConfirmDialog) bool {
	if body := dialog.formattedWarning(cp.styles); body != "" {
		_ = cp.Block(body)
	}
	return cp.confirmYesNo(dialog.Question, dialog.DefaultYes)
}

// ConfirmWithWarning prints warning notice text (when non-empty), then the standard confirm line.
func (cp *ConsolePresenter) ConfirmWithWarning(warning, question string) bool {
	return cp.ConfirmWithDialog(NewConfirmDialog(question, warning))
}

func (cp *ConsolePresenter) confirmYesNo(question string, defaultYes bool) bool {
	question = strings.TrimSpace(question)
	if question == "" {
		return false
	}
	reader := bufio.NewReader(os.Stdin)
	suffix := " [y/N]: "
	if defaultYes {
		suffix = " [Y/n]: "
	}
	_ = cp.blockWriter().Prompt(cp.styles.Warning(question) + suffix)

	input, err := reader.ReadString('\n')
	if err != nil {
		return false
	}
	cp.recordPromptEcho()

	input = strings.TrimSpace(strings.ToLower(input))
	return input == "y" || input == "yes" || (input == "" && defaultYes)
}

// Prompt asks the user for text input and returns the response
func (cp *ConsolePresenter) Prompt(prompt string) string {
	reader := bufio.NewReader(os.Stdin)
	fmt.Fprintf(cp.blockWriter(), "%s: ", prompt)

	input, err := reader.ReadString('\n')
	if err != nil {
		return ""
	}
	cp.recordPromptEcho()

	return strings.TrimSpace(input)
}

// recordPromptEcho notes the newline a terminal echoes when the user presses Enter.
// Piped stdin is not echoed, so nothing is recorded.
func (cp *ConsolePresenter) recordPromptEcho() {
	fd := os.Stdin.Fd()
	if !isatty.IsTerminal(fd) && !isatty.IsCygwinTerminal(fd) {
		return
	}
	cp.blockWriter().EchoedNewline()
}

// PromptRequired asks for input and keeps prompting until a non-empty response is provided
func (cp *ConsolePresenter) PromptRequired(prompt string) string {
	for {
		response := cp.Prompt(prompt)
		if response != "" {
			return response
		}
		fmt.Fprintf(cp.blockWriter(), "Input required, please try again.\n")
	}
}
