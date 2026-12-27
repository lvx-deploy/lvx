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
	"testing"
)

func TestFormatRuntimeResolveLabel(t *testing.T) {
	tests := []struct {
		ref  string
		want string
	}{
		{"", "vllm@v0.34.0"},
		{"vllm", "vllm@v0.34.0"},
		{"vllm:latest", "vllm@latest"},
		{"vllm:v0.24.0", "vllm@v0.24.0"},
	}
	for _, tt := range tests {
		if got := FormatRuntimeResolveLabel(tt.ref); got != tt.want {
			t.Fatalf("FormatRuntimeResolveLabel(%q) = %q, want %q", tt.ref, got, tt.want)
		}
	}
}

func TestFormatModelResolveLabel(t *testing.T) {
	if got := FormatModelResolveLabel(" BAAI/bge-small-en-v1.5 "); got != "BAAI/bge-small-en-v1.5" {
		t.Fatalf("FormatModelResolveLabel() = %q", got)
	}
}
