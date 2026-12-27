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

package common

import "testing"

func TestParseEdgeEnabled(t *testing.T) {
	tests := []struct {
		in      string
		want    bool
		wantErr bool
	}{
		{"", true, false},
		{"true", true, false},
		{"TRUE", true, false},
		{"false", false, false},
		{"FALSE", false, false},
		{"maybe", false, true},
	}
	for _, tc := range tests {
		got, err := ParseEdgeEnabled(tc.in)
		if tc.wantErr {
			if err == nil {
				t.Fatalf("ParseEdgeEnabled(%q): expected error", tc.in)
			}
			continue
		}
		if err != nil {
			t.Fatalf("ParseEdgeEnabled(%q): %v", tc.in, err)
		}
		if got != tc.want {
			t.Fatalf("ParseEdgeEnabled(%q) = %v, want %v", tc.in, got, tc.want)
		}
	}
}

func TestEdgeDesired(t *testing.T) {
	if !EdgeDesired(true, true) {
		t.Fatal("expected enabled edge desired")
	}
	if EdgeDesired(false, true) {
		t.Fatal("expected disabled edge not desired")
	}
	if !EdgeDesired(false, false) {
		t.Fatal("expected default desired when edge block absent")
	}
}
