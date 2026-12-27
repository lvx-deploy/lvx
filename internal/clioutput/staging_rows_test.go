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
	"testing"
)

func TestFormatStagingAssetRow_AlignsNameColumn(t *testing.T) {
	got := FormatStagingAssetRow("tiny-model", "READY     completed 1h ago")
	if !strings.HasPrefix(got, "  tiny-model") {
		t.Fatalf("got %q", got)
	}
	if len(got) < 26 {
		t.Fatalf("expected padded name column, got %q", got)
	}
}

func TestFormatStagingSubRow_Indent(t *testing.T) {
	got := FormatStagingSubRow("boot: running")
	if got != StagingStatusSubIndent+"boot: running" {
		t.Fatalf("got %q", got)
	}
}
