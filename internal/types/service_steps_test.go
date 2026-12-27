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

type serviceStepContract struct {
	Deploy       []string            `json:"deploy"`
	Delete       []string            `json:"delete"`
	Metadata     map[string]StepMeta `json:"metadata"`
	Labels       map[string]string   `json:"labels"`
	UpdateLabels map[string]string   `json:"update_labels"`
}

// The fixture was captured from the independent tables before consolidation.
func TestServiceStepContract(t *testing.T) {
	data, err := os.ReadFile("testdata/service_steps.golden")
	if err != nil {
		t.Fatal(err)
	}
	var want serviceStepContract
	if err := json.Unmarshal(data, &want); err != nil {
		t.Fatal(err)
	}
	got := serviceStepContract{AWSServiceDeployStepOrder, AWSServiceDeleteStepOrder, ServiceStepMetadata, ServiceStepDisplayName, ServiceStepUpdateDisplayName}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("service journal contract changed:\ngot %#v\nwant %#v", got, want)
	}
}

func TestStepCatalogProjectionsDoNotMutateOwner(t *testing.T) {
	before := ServiceSteps.Steps(0)
	steps := ServiceSteps.Steps(0)
	steps[0].Name = "mutated"
	order := ServiceSteps.Order(StepSequenceDeploy)
	order[0] = "mutated"
	labels := ServiceSteps.Labels(false)
	labels[before[0].Key] = "mutated"
	meta := ServiceSteps.Metadata()
	delete(meta, before[0].Key)
	if !reflect.DeepEqual(before, ServiceSteps.Steps(0)) {
		t.Fatal("projection mutated canonical descriptors")
	}
}

func TestStepCatalogRejectsIncompleteAndDuplicateDescriptors(t *testing.T) {
	good := ServiceSteps.Steps(0)[0]
	for name, steps := range map[string][]StepDescriptor{"incomplete": {{}}, "duplicate": {good, good}} {
		t.Run(name, func(t *testing.T) {
			defer func() {
				if recover() == nil {
					t.Fatal("invalid catalog accepted")
				}
			}()
			newStepCatalog(steps)
		})
	}
}
