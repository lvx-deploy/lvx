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

package pipeline

import "testing"

func TestSequencePreservesDeploymentBarriers(t *testing.T) {
	positions := map[ID]int{}
	projections := map[Projection]bool{}
	for i, phase := range Sequence() {
		if phase.ID == "" || phase.Condition == "" {
			t.Fatalf("incomplete phase: %+v", phase)
		}
		if _, exists := positions[phase.ID]; exists {
			t.Fatalf("duplicate phase %q", phase.ID)
		}
		positions[phase.ID] = i
		for _, projection := range phase.Display {
			if projections[projection] {
				t.Fatalf("duplicate display projection %q", projection)
			}
			projections[projection] = true
		}
	}
	for _, pair := range [][2]ID{{Foundation, ModelWorkers}, {ImageDeleteEarly, ImageWorkers}, {KeyDelete, EndpointDelete}, {EndpointDelete, AuthBeforeServices}, {AuthBeforeServices, Services}, {EndpointRewire, Services}, {Services, FoundationDelete}, {FoundationDelete, EndpointApply}, {EndpointApply, KeyApply}, {KeyApply, AuthAfterDeploy}, {AuthAfterDeploy, ProjectDelete}, {ProjectDelete, FinalSave}, {FinalSave, LocalPurge}} {
		if positions[pair[0]] >= positions[pair[1]] {
			t.Fatalf("%s must precede %s", pair[0], pair[1])
		}
	}
}

func TestSequenceReturnsDetachedSpecifications(t *testing.T) {
	first := Sequence()
	first[1].Display[0] = "changed"
	first[1].Condition = "changed"
	second := Sequence()
	if second[1].Display[0] != FoundationCreateOp || second[1].Condition == "changed" {
		t.Fatal("sequence can be mutated by a consumer")
	}
}
