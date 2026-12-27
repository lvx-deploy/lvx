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

package purge

import (
	"bytes"
	"strings"
	"testing"

	"lvx-deploy/internal/clioutput/styles"
)

func TestPurgeInventoryOrdersDependenciesAndShowsUnknown(t *testing.T) {
	found := map[string]struct{}{
		"bootstrap_stack\tstack": {}, "vpc\tvpc-1": {}, "snapshot\tsnap-1": {},
		"ami\tami-1": {}, "subnet\tsubnet-1": {}, "auto_scaling_group\tasg-1": {},
		"load_balancer\talb-1": {}, "nat_gateway\tnat-1": {}, "unknown\tthing": {},
		"listener_rule\trule-1": {}, "listener\tlistener-1": {},
	}
	candidates, err := orderedCandidates(found)
	if err != nil {
		t.Fatal(err)
	}
	positions := map[string]int{}
	for i, c := range candidates {
		positions[c.resourceType] = i
	}
	for _, pair := range [][2]string{{"listener_rule", "listener"}, {"listener", "load_balancer"}, {"auto_scaling_group", "subnet"}, {"load_balancer", "subnet"}, {"nat_gateway", "subnet"}, {"subnet", "vpc"}, {"ami", "snapshot"}, {"snapshot", "bootstrap_stack"}, {"bootstrap_stack", "unknown"}} {
		if positions[pair[0]] >= positions[pair[1]] {
			t.Errorf("%s must come before %s", pair[0], pair[1])
		}
	}
	var out bytes.Buffer
	if err := writeCandidatePlan(&out, styles.New(false), options{}, found); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"unclassified", "unknown", "Unclassified resources block cleanup", "No resources were deleted"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("missing %q", want)
		}
	}
}

func TestPurgeInventoryRejectsMalformedCandidate(t *testing.T) {
	if _, err := orderedCandidates(map[string]struct{}{"invalid": {}}); err == nil {
		t.Fatal("expected malformed candidate error")
	}
}
