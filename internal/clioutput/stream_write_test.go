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

func TestWriteStreamStatus_NoLeadingNewline(t *testing.T) {
	sty := styles.New(false)
	var buf bytes.Buffer
	if err := WriteStreamStatus(&buf, sty, CheckboxSuccess, "ok"); err != nil {
		t.Fatal(err)
	}
	got := buf.String()
	if strings.HasPrefix(got, "\n") {
		t.Fatalf("must not lead with newline: %q", got)
	}
}

func TestStreamWriter_EndBlock(t *testing.T) {
	var buf bytes.Buffer
	sw := NewStreamWriter(&buf, styles.New(false))
	_ = sw.EndBlock()
	_ = sw.WriteLine("running")
	_ = sw.WriteLine("done")
	_ = sw.EndBlock()
	_ = sw.EndBlock()
	_ = sw.WriteLine("next")
	if got, want := buf.String(), "running\ndone\n\nnext\n"; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}
