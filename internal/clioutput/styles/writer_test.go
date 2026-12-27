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

package styles

import (
	"bytes"
	"io"
	"testing"
)

func TestStyledWriter_DisabledReturnsIdentity(t *testing.T) {
	var buf bytes.Buffer
	got := StyledWriter(&buf, false)
	if got != &buf {
		t.Fatalf("expected same writer when disabled, got %T", got)
	}
}

func TestStyledWriter_NilPassthrough(t *testing.T) {
	if got := StyledWriter(nil, true); got != nil {
		t.Fatalf("expected nil, got %T", got)
	}
	if got := StyledWriter(nil, false); got != nil {
		t.Fatalf("expected nil, got %T", got)
	}
}

func TestStyledWriter_EnabledWraps(t *testing.T) {
	var buf bytes.Buffer
	got := StyledWriter(&buf, true)
	if got == nil {
		t.Fatal("expected non-nil writer")
	}
	if got == &buf {
		t.Fatal("expected wrapped writer when enabled")
	}
	if _, err := io.WriteString(got, "ok"); err != nil {
		t.Fatalf("write: %v", err)
	}
	if buf.String() != "ok" {
		t.Fatalf("expected passthrough write, got %q", buf.String())
	}
}
