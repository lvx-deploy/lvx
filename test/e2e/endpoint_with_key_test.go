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

package e2e

import (
	"regexp"
	"strings"
	"testing"
)

func TestEndpointAdd_WithKeyLinksKeyToEndpoint(t *testing.T) {
	h := NewTestHelper(t)
	_, _, serviceID := h.setupImageServicePlan(t)

	out := h.Run("endpoint", "add", serviceID, "--name", "api", "--with-key=team", "--yes").AssertSuccess(t)
	out.AssertContains(t, "New endpoint added")
	out.AssertContains(t, "New key added")

	plan := h.ReadPlanFile()
	link := regexp.MustCompile(`endpoint_id: (ept-[a-z0-9]{8})`).FindStringSubmatch(plan)
	if len(link) != 2 {
		t.Fatalf("missing key endpoint_id in plan:\n%s", plan)
	}
	if !strings.Contains(plan, "id: "+link[1]) {
		t.Fatalf("key references unknown endpoint %q:\n%s", link[1], plan)
	}
	if !strings.Contains(plan, "name: team") {
		t.Fatalf("expected companion key name team in plan:\n%s", plan)
	}
}
