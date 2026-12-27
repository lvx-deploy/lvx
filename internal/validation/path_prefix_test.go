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

package validation

import "testing"

func TestEnsurePathPrefixLeadingSlash(t *testing.T) {
	tests := []struct {
		in, want string
	}{
		{"", ""},
		{"/", "/"},
		{"/v1", "/v1"},
		{"v1", "/v1"},
		{" chat", "/chat"},
	}
	for _, tc := range tests {
		if got := EnsurePathPrefixLeadingSlash(tc.in); got != tc.want {
			t.Fatalf("EnsurePathPrefixLeadingSlash(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestPathPrefixAcceptsMissingLeadingSlash(t *testing.T) {
	if err := PathPrefix("v1"); err != nil {
		t.Fatalf("expected v1 to be valid after normalization, got %v", err)
	}
}

func TestPathPrefixRejectsTrailingSlash(t *testing.T) {
	if err := PathPrefix("v1/"); err == nil {
		t.Fatal("expected trailing slash to be rejected")
	}
}
