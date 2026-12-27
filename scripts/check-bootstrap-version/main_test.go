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

package main

import (
	"strings"
	"testing"
)

func TestCheckVersion(t *testing.T) {
	const base = `Description: Original
Parameters:
  BootstrapTemplateVersion:
    Default: "31"
    Description: Revision
Resources:
  Role:
    Properties:
      Name: !Ref ProjectID
      Actions: [read, write]
`
	change := func(from, to string) string { return strings.Replace(base, from, to, 1) }
	for _, tc := range []struct{ name, current, wantErr string }{
		{"unchanged", base, ""},
		{"layout", change("[read, write]", "\n        - 'read' # first\n        - write"), ""},
		{"key order", change("Name: !Ref ProjectID\n      Actions: [read, write]", "Actions: [read, write]\n      Name: !Ref ProjectID"), ""},
		{"template description", change("Original", "Updated"), ""},
		{"parameter description", change("Revision", "Updated"), ""},
		{"permission", change("write", "delete"), "above 31"},
		{"tag", change("!Ref", "!Sub"), "above 31"},
		{"literal", change("!Ref ", ""), "above 31"},
		{"bump", strings.Replace(change("write", "delete"), "31", "32", 1), ""},
		{"decrease", change("31", "30"), "decreased"},
		{"invalid", change("31", "031"), "positive integer"},
		{"missing", change("Default", "Other"), "positive integer"},
		{"malformed", "Parameters: [", "working template"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := checkVersion([]byte(base), []byte(tc.current))
			if (err == nil) != (tc.wantErr == "") || (err != nil && !strings.Contains(err.Error(), tc.wantErr)) {
				t.Fatalf("got %v, want error containing %q", err, tc.wantErr)
			}
		})
	}
}
