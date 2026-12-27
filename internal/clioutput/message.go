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
)

// MessageLevel defines the severity level of a message
type MessageLevel int

const (
	LevelInfo MessageLevel = iota
	LevelHint
	LevelSuccess
	LevelWarning
	LevelError
)

// Message represents a structured output message
type Message struct {
	Level   MessageLevel
	Title   string
	Details string
	Code    string
}

// NewMessage creates a new message with the given parameters
func NewMessage(level MessageLevel, code, title, details string) Message {
	return Message{
		Level:   level,
		Title:   title,
		Details: details,
		Code:    code,
	}
}

// InfoMessage creates an info-level message
func InfoMessage(code, title, details string) Message {
	return NewMessage(LevelInfo, code, title, details)
}

// InfoHintMessage creates a scan hint (ℹ glyph). Use for GPU sizing and similar inline hints;
// use InfoMessage for cyan next-step guidance without a glyph.
func InfoHintMessage(code, title, details string) Message {
	return NewMessage(LevelHint, code, title, details)
}

// SuccessMessage creates a success-level message
func SuccessMessage(code, title, details string) Message {
	return NewMessage(LevelSuccess, code, title, details)
}

// WarningMessage creates a warning-level message
func WarningMessage(code, title, details string) Message {
	return NewMessage(LevelWarning, code, title, details)
}

// ErrorMessage creates an error-level message
func ErrorMessage(code, title, details string) Message {
	return NewMessage(LevelError, code, title, details)
}

// DisplayValidationErrors displays validation error messages via the context
// presenter (Lip Gloss styles) and returns a Displayed error so ReportError
// does not reprint. Returns nil if errMsgs is empty.
func DisplayValidationErrors(ctx context.Context, errMsgs []string) error {
	if len(errMsgs) == 0 {
		return nil
	}

	presenter := FromContext(ctx)
	for _, errMsg := range errMsgs {
		msg := ErrorMessage("", "Validation Error", errMsg)
		_ = presenter.Message(msg)
	}
	return Displayed(fmt.Errorf("invalid flags provided"))
}

// MessageRegistry holds all application messages
type MessageRegistry struct {
	messages map[string]Message
}

// NewMessageRegistry creates a new message registry
func NewMessageRegistry() *MessageRegistry {
	return &MessageRegistry{
		messages: initializeMessages(),
	}
}

// Get retrieves a message by code and optionally formats it with arguments
func (r *MessageRegistry) Get(code string, args ...any) Message {
	msg, exists := r.messages[code]
	if !exists {
		// Return a fallback message if code not found
		return Message{
			Level:   LevelError,
			Code:    "UNKNOWN_MESSAGE",
			Title:   "Unknown Message",
			Details: fmt.Sprintf("Message code '%s' not found", code),
		}
	}

	// Format details with provided arguments if any
	if len(args) > 0 {
		msg.Details = fmt.Sprintf(msg.Details, args...)
	}

	return msg
}

// Add registers a new message in the registry
func (r *MessageRegistry) Add(code string, msg Message) {
	msg.Code = code
	r.messages[code] = msg
}

// DefaultMessageRegistry is the global message registry instance
var DefaultMessageRegistry = NewMessageRegistry()
