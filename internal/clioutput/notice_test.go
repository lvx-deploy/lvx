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

func TestWarnNotice_UsesSessionFromContext(t *testing.T) {
	stderr := &bytes.Buffer{}
	cp := &ConsolePresenter{
		stdout: &bytes.Buffer{},
		stderr: stderr,
		styles: styles.New(false),
	}
	ctx := WithPresenter(t.Context(), cp)
	WarnNotice(ctx, "subnet %s", "duplicate")
	if !strings.Contains(stderr.String(), "<!>") {
		t.Fatalf("stderr: %q", stderr.String())
	}
}

func TestWarnNotice_FallsBackWithoutSession(t *testing.T) {
	WarnNotice(t.Context(), "no session attached")
}

func TestInfoNotice_UsesSessionFromContext(t *testing.T) {
	stdout := &bytes.Buffer{}
	stderr := &bytes.Buffer{}
	cp := &ConsolePresenter{
		stdout: stdout,
		stderr: stderr,
		styles: styles.New(false),
	}
	ctx := WithPresenter(t.Context(), cp)
	InfoNotice(ctx, "  → Waiting for load balancer%s", ProgressEllipsis)
	if stdout.Len() == 0 {
		t.Fatalf("expected info on session stdout, got empty")
	}
	if strings.Contains(stderr.String(), "→") {
		t.Fatal("InfoNotice must use stdout, not stderr")
	}
}

func TestWarnNotice_DoesNotWriteSessionStdout(t *testing.T) {
	stdout := &bytes.Buffer{}
	stderr := &bytes.Buffer{}
	cp := &ConsolePresenter{
		stdout: stdout,
		stderr: stderr,
		styles: styles.New(false),
	}
	ctx := WithPresenter(t.Context(), cp)
	WarnNotice(ctx, "cleanup skipped")
	if stdout.Len() != 0 {
		t.Fatalf("WarnNotice must use stderr only, stdout=%q", stdout.String())
	}
}
