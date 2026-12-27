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

package network

import (
	"lvx-deploy/internal/types"
	"testing"
)

func TestNetworkStepBindingCoverage(t *testing.T) {
	d := &Deployer{}
	audit := &AuditResult{StepReadiness: buildStepReadiness(ExpectedTopology{}, ObservedNetworkState{}, false)}
	for _, step := range d.deploySteps() {
		if err := validateNetworkBinding(step.key, step.fn, audit); err != nil {
			t.Fatal(err)
		}
	}
	for _, steps := range [][]deleteStep{d.deleteSteps(), d.stepsFromOrder(types.AWSNetworkEdgeDeleteStepOrder)} {
		for _, step := range steps {
			if err := validateNetworkBinding(step.Key, step.Fn, audit); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := validateNetworkBinding("missing", nil, audit); err == nil {
		t.Fatal("missing execute accepted")
	}
	if err := validateNetworkBinding("missing", d.createVPC, audit); err == nil {
		t.Fatal("missing readiness accepted")
	}
}
