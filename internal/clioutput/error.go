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
	"errors"
)

// DisplayedError wraps an error that has already been shown to the user via
// the Presenter. ReportError skips reprinting these.
type DisplayedError struct {
	err error
}

// Error implements the error interface.
func (e *DisplayedError) Error() string {
	if e == nil || e.err == nil {
		return ""
	}
	return e.err.Error()
}

// Unwrap returns the underlying error.
func (e *DisplayedError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.err
}

// Displayed marks err as already shown to the user. ReportError will not
// reprint it. Nil is returned unchanged. Nested DisplayedError is not wrapped again.
func Displayed(err error) error {
	if err == nil {
		return nil
	}
	var already *DisplayedError
	if errors.As(err, &already) {
		return err
	}
	return &DisplayedError{err: err}
}

// ReportError writes a single styled error line as a block on the stderr of the presenter in
// ctx, unless err was already shown (DisplayedError). Nil is a no-op.
func ReportError(ctx context.Context, err error) {
	if err == nil {
		return
	}
	var displayed *DisplayedError
	if errors.As(err, &displayed) {
		return
	}
	cp := ConsoleFromContext(ctx)
	_ = cp.stderrBlockWriter().Block(StatusLine(cp.styles, CheckboxFail, err.Error()))
}
