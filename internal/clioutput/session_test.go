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
	"strings"
	"testing"

	"lvx-deploy/internal/clioutput/styles"
)

func TestConsolePresenter_ImplementsSession(t *testing.T) {
	var s Session = NewConsolePresenter()
	if s.Styles() == nil {
		t.Fatal("expected styles")
	}
}

func TestSessionFromContext(t *testing.T) {
	ctx := WithPresenter(t.Context(), NewConsolePresenter())
	if SessionFromContext(ctx) == nil {
		t.Fatal("expected session from console presenter")
	}
}

func TestSessionWarnInfo(t *testing.T) {
	stdout := &bytes.Buffer{}
	stderr := &bytes.Buffer{}
	sty := styles.New(false)
	cp := &ConsolePresenter{
		stdout: stdout,
		stderr: stderr,
		styles: sty,
	}
	if err := cp.Warn("subnet %s", "duplicate"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(stderr.String(), "<!>") {
		t.Fatalf("warn stderr: %q", stderr.String())
	}
	if err := cp.Info("  → waiting%s", ProgressEllipsis); err != nil {
		t.Fatal(err)
	}
	if stdout.Len() == 0 {
		t.Fatal("expected info on stdout")
	}
}
