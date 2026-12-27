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

// networkDeleteEC2Actions are EC2 calls used by internal/deploy/providers/aws/network/delete*.go.
// They must be allowed without aws:ResourceTag conditions - IAM often authorizes these APIs
// against subnet/route-table ARNs that do not satisfy ResourceTag ABAC (see deploy failures).
var networkDeleteEC2Actions = []string{
	"ec2:DisassociateRouteTable",
	"ec2:DeleteRouteTable",
	"ec2:DeleteRoute",
	"ec2:DeleteSubnet",
	"ec2:DetachInternetGateway",
	"ec2:DeleteInternetGateway",
	"ec2:DeleteVpc",
	"ec2:DeleteSecurityGroup",
	"ec2:RevokeSecurityGroupIngress",
	"ec2:RevokeSecurityGroupEgress",
	"ec2:DeleteNatGateway",
	"ec2:ReleaseAddress",
	"ec2:CreateTags",
}

func TestAutomationRoleNetworkDeleteEC2NotResourceTagGatedOnly(t *testing.T) {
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
		for _, action := range networkDeleteEC2Actions {
			if !statementsAllowAction(stmts, []string{policy}, action, true) {
				t.Errorf("%s: %s only allowed via ResourceTag-gated statements (or missing); network delete will 403 in AWS", policy, action)
			}
		}
	}
}
