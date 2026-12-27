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

package types

import (
	"encoding/json"
	"os"
	"reflect"
	"testing"
)

func TestNetworkStepContract(t *testing.T) {
	assertStepContract(t, "testdata/network_steps.golden", map[string]any{
		"orders": map[string][]string{"AWSDeployStepOrder": AWSDeployStepOrder, "AWSDeleteStepOrder": AWSDeleteStepOrder, "AWSNetworkFoundationStepOrder": AWSNetworkFoundationStepOrder, "AWSNetworkEdgeStepOrder": AWSNetworkEdgeStepOrder, "AWSNetworkEdgeDeleteStepOrder": AWSNetworkEdgeDeleteStepOrder},
		"labels": StepDisplayName, "metadata": StepMetadata, "ops": StepOpTemplates,
		"apply": map[string][]string{"StepSequenceFoundationApply": NetworkSteps.Order(StepSequenceFoundationApply), "StepSequenceEdgeApply": NetworkSteps.Order(StepSequenceEdgeApply), "StepSequenceDeleteApply": NetworkSteps.Order(StepSequenceDeleteApply)},
	})
}

func assertStepContract(t *testing.T, fixture string, actual any) {
	t.Helper()
	expected, err := os.ReadFile(fixture)
	if err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(actual)
	if err != nil {
		t.Fatal(err)
	}
	var got, want any
	if err := json.Unmarshal(expected, &want); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("step contract changed: got %s; want %s", data, expected)
	}
}

func TestNetworkStepProjectionsDoNotShareNestedSlices(t *testing.T) {
	before := NetworkSteps.Steps(0)
	projection := NetworkSteps.Steps(0)
	for i := range projection {
		if len(projection[i].Placements) > 0 {
			projection[i].Placements[0].Position = 999
		}
		if len(projection[i].Ops) > 0 {
			projection[i].Ops[0].Label = "mutated"
		}
	}
	for key, ops := range NetworkSteps.OpTemplates() {
		ops[0].Label = key
	}
	if !reflect.DeepEqual(before, NetworkSteps.Steps(0)) {
		t.Fatal("nested projection mutated owner")
	}
}
