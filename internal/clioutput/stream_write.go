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

// WriteStreamLine writes one formatted stream line (no leading newline).
func WriteStreamLine(w io.Writer, line string) error {
	_, err := io.WriteString(w, FormatStreamLine(line))
	return err
}

// WriteStreamStatus writes a StatusLine for incremental stdout (no leading newline).
func WriteStreamStatus(w io.Writer, sty *styles.Styles, kind CheckboxKind, body string) error {
	_, err := io.WriteString(w, FormatStreamStatus(sty, kind, body))
	return err
}

// WriteStreamMultiline writes each line of text using WriteStreamLine (no leading newline on the block).
func WriteStreamMultiline(w io.Writer, text string) error {
	text = strings.TrimRight(text, "\n")
	if text == "" {
		return nil
	}
	for _, line := range strings.Split(text, "\n") {
		if err := WriteStreamLine(w, line); err != nil {
			return err
		}
	}
	return nil
}
