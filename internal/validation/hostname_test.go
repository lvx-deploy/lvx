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

import (
	"strings"
	"testing"
)

func TestHostname(t *testing.T) {
	tests := []struct {
		name    string
		input   string
		wantErr string
	}{
		{name: "empty allowed", input: ""},
		{name: "subdomain", input: "api.example.com"},
		{name: "deeper subdomain", input: "llm.models.example.com"},
		{name: "apex rejected", input: "example.com", wantErr: "apex domains"},
		{name: "single label", input: "localhost", wantErr: "at least one dot"},
		{name: "protocol rejected", input: "https://api.example.com", wantErr: "must not include protocol"},
		{name: "path rejected", input: "api.example.com/v1", wantErr: "must not include path"},
		{name: "trailing dot rejected", input: "api.example.com.", wantErr: "trailing dot"},
		{name: "ip rejected", input: "1.2.3.4", wantErr: "IP address"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := Hostname(tt.input)
			if tt.wantErr == "" {
				if err != nil {
					t.Fatalf("Hostname(%q) unexpected error: %v", tt.input, err)
				}
				return
			}
			if err == nil {
				t.Fatalf("Hostname(%q) expected error containing %q", tt.input, tt.wantErr)
			}
			if !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("Hostname(%q) error = %q, want substring %q", tt.input, err.Error(), tt.wantErr)
			}
		})
	}
}
