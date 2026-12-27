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

package endpoint

import (
	"lvx-deploy/internal/types"
	"testing"
)

func TestEndpointStepBindingCoverage(t *testing.T) {
	d := &Deployer{state: &EndpointDeploymentState{}}
	for _, hostname := range []string{"", "api.example.test"} {
		d.state.Hostname = hostname
		endpoint := types.Endpoint{}
		endpoint.Plan.Hostname = hostname
		audit := &EndpointAuditResult{StepReadiness: buildEndpointStepReadiness(ObservedEndpointState{}, endpoint, false, false)}
		if err := validateEndpointSteps(d.fullDeploySteps(), audit, true); err != nil {
			t.Fatal(err)
		}
	}
	if err := validateEndpointSteps(d.deleteSteps(), nil, false); err != nil {
		t.Fatal(err)
	}
	if err := validateEndpointSteps([]deployStep{{key: "missing"}}, nil, false); err == nil {
		t.Fatal("missing execute accepted")
	}
	if err := validateEndpointSteps(d.fullDeploySteps(), nil, true); err == nil {
		t.Fatal("missing readiness accepted")
	}
}
