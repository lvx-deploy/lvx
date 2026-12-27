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

package template

import "testing"

// networkDeleteELBv2Actions are ELBv2 calls from network/delete_steps.go (edge teardown).
var networkDeleteELBv2Actions = []string{
	"elasticloadbalancing:DeleteListener",
	"elasticloadbalancing:DeleteLoadBalancer",
	"elasticloadbalancing:DeleteTargetGroup",
	"elasticloadbalancing:DeregisterTargets",
}

func TestAutomationRoleNetworkDeleteELBv2NotResourceTagGatedOnly(t *testing.T) {
	t.Parallel()

	vars := map[string]string{
		"AWS::AccountId": "123456789012",
		"ProjectID":      "prj-test1234",
		"AWSRegion":      "us-west-2",
	}
	stmts, err := AutomationRolePermissions(IAMStackYAML, vars)
	if err != nil {
		t.Fatalf("AutomationRolePermissions: %v", err)
	}

	for _, policy := range []string{"LvxDeployBoundaryPolicy", "LvxDeployPolicyNetwork"} {
		for _, action := range networkDeleteELBv2Actions {
			if !statementsAllowAction(stmts, []string{policy}, action, true) {
				t.Errorf("%s: %s only allowed via ResourceTag-gated statements (or missing); edge delete may 403 in AWS", policy, action)
			}
		}
	}
}
