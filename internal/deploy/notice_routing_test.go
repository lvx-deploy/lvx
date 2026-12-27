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

package deploy

import (
	"bytes"
	"strings"
	"testing"

	"lvx-deploy/internal/clioutput"
)

// Deploy/AWS paths should emit side warnings via WarnNotice(ctx, …) so stderr uses the command Session.
func TestWarnNotice_RoutesThroughDeployContext(t *testing.T) {
	stderr := &bytes.Buffer{}
	stdout := &bytes.Buffer{}
	cp := clioutput.NewTestConsolePresenter(stdout, stderr)
	ctx := clioutput.WithPresenter(t.Context(), cp)

	clioutput.WarnNotice(ctx, "service audit: live discovery unavailable (%v); using journal hints", "timeout")

	if stdout.Len() != 0 {
		t.Fatalf("WarnNotice must not write to stdout, got %q", stdout.String())
	}
	if !strings.Contains(stderr.String(), "<!>") {
		t.Fatalf("expected styled warn on session stderr, got %q", stderr.String())
	}
	if !strings.Contains(stderr.String(), "journal hints") {
		t.Fatalf("expected message body on stderr, got %q", stderr.String())
	}
}
