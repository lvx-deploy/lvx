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
	"time"

	"lvx-deploy/internal/clioutput/styles"
)

func TestWriteStreamProgressStepRunning(t *testing.T) {
	var buf bytes.Buffer
	if err := WriteStreamProgressStepRunning(&buf, "12:00:00", "Resolve AWS credentials"); err != nil {
		t.Fatal(err)
	}
	got := buf.String()
	if !strings.Contains(got, "12:00:00  Resolving AWS credentials"+ProgressEllipsis) {
		t.Fatalf("got %q", got)
	}
}

func TestWriteStreamMultiline(t *testing.T) {
	var buf bytes.Buffer
	if err := WriteStreamMultiline(&buf, "line1\nline2\n"); err != nil {
		t.Fatal(err)
	}
	if got := buf.String(); got != "line1\nline2\n" {
		t.Fatalf("got %q", got)
	}
}

func TestLogProgressStepSuccess(t *testing.T) {
	if LogProgressStepSuccess(5 * time.Second) {
		t.Fatal("5s should not log success line")
	}
	if !LogProgressStepSuccess(5*time.Second + time.Millisecond) {
		t.Fatal(">5s should log success line")
	}
}

func TestWriteStreamProgressStepSuccess(t *testing.T) {
	var buf bytes.Buffer
	sty := styles.New(false)
	if err := WriteStreamProgressStepSuccess(&buf, sty, "12:00:02", "Resolving AWS credentials     (2s)"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(buf.String(), "[✓]") {
		t.Fatalf("got %q", buf.String())
	}
}
