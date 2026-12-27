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

package render

import (
	"bytes"
	"strings"
	"testing"

	"lvx-deploy/internal/types/common"
)

func TestRenderer_NetworkEdgeSectionHeading(t *testing.T) {
	var buf bytes.Buffer
	r := NewRendererWithWriter(&buf).WithInteractive(false)

	r.OnNetworkEdgeStart(common.ActionCreate)

	out := buf.String()
	if !strings.Contains(out, "Deploying Network Edge") {
		t.Fatalf("expected edge heading:\n%s", out)
	}
}

func TestRenderer_NetworkDeleteHeadings(t *testing.T) {
	tests := []struct {
		name    string
		heading string
		success string
	}{
		{name: "edge", heading: "Deleting Network Edge", success: "Network edge deleted successfully"},
		{name: "network", heading: "Deleting Network", success: "Network deleted successfully"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := networkDeleteHeading(tc.name); got != tc.heading {
				t.Fatalf("networkDeleteHeading(%q) = %q, want %q", tc.name, got, tc.heading)
			}
			if got := networkDeleteSuccess(tc.name); got != tc.success {
				t.Fatalf("networkDeleteSuccess(%q) = %q, want %q", tc.name, got, tc.success)
			}
		})
	}
}
