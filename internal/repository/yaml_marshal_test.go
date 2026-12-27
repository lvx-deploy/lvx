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

package repository

import (
	"strings"
	"testing"
)

func TestMarshalYAML_UsesTwoSpaceIndent(t *testing.T) {
	v := map[string]any{
		"meta": map[string]any{
			"created_at": "2026-01-01T00:00:00Z",
		},
	}
	data, err := MarshalYAML(v)
	if err != nil {
		t.Fatalf("MarshalYAML: %v", err)
	}
	if !strings.Contains(string(data), "meta:\n  created_at:") {
		t.Fatalf("want 2-space nested indent, got %q", data)
	}
	if strings.Contains(string(data), "\n    created_at:") {
		t.Fatalf("want 2-space indent per level, not 4: %q", data)
	}
}
