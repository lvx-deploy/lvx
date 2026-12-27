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
	"strings"
)

// CompactPage prints a compact command header, optional muted activity lines, then a document body.
// Use when cloud reads happen after the header; the body formatter must omit the header (see plan.Formatter.WithOmitHeader).
type CompactPage struct {
	session Session
	sw      StreamWriter
}

// NewCompactPage returns a writer over session stdout and styles.
func NewCompactPage(session Session) *CompactPage {
	return &CompactPage{
		session: session,
		sw:      NewStreamWriterFromSession(session),
	}
}

// Start prints the compact header as one block.
func (p *CompactPage) Start(header string) error {
	return p.session.Block(strings.TrimSpace(header))
}

// Note prints one muted activity line (in-flight cloud work).
func (p *CompactPage) Note(text string) {
	text = strings.TrimSpace(text)
	if text == "" {
		return
	}
	_ = p.sw.WriteLine(ActivityLine(p.session.Styles(), text))
}

// Finish ends the activity block and writes the document body (header omitted).
func (p *CompactPage) Finish(body string) error {
	_ = p.sw.EndBlock()
	if strings.TrimSpace(body) == "" {
		return nil
	}
	return p.session.Write(body)
}
