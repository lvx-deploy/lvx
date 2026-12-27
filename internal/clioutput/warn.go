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
	"fmt"
	"io"
	"os"

	"lvx-deploy/internal/clioutput/styles"
)

func writeWarnLine(w io.Writer, sty *styles.Styles, msg string) error {
	_, err := fmt.Fprintln(styles.StyledWriter(w, sty.Enabled()), StatusLine(sty, CheckboxWarn, msg))
	return err
}

func writeInfoLine(w io.Writer, sty *styles.Styles, msg string) error {
	_, err := fmt.Fprintln(styles.StyledWriter(w, sty.Enabled()), InfoLine(sty, msg))
	return err
}

// Warnf writes a styled warning line to stderr (fallback when ctx has no Session).
// Prefer Session.Warn when a Presenter/Session is in scope.
func Warnf(format string, args ...any) {
	sty := styles.New(styles.DetectEnabled())
	_ = writeWarnLine(os.Stderr, sty, fmt.Sprintf(format, args...))
}

// Infof writes a styled info line to stdout.
// Prefer Session.Info when a Presenter/Session is in scope.
func Infof(format string, args ...any) {
	sty := styles.New(styles.DetectEnabled())
	_ = writeInfoLine(os.Stdout, sty, fmt.Sprintf(format, args...))
}
