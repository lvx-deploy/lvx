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

// ec2ServiceQuotaReadActions are the Service Quotas reads used to compare an
// applied On-Demand vCPU cap with the instances a deploy will launch.
var ec2ServiceQuotaReadActions = []string{
	"servicequotas:GetServiceQuota",
	"servicequotas:GetAWSDefaultServiceQuota",
	"servicequotas:ListServiceQuotas",
	"servicequotas:ListAWSDefaultServiceQuotas",
}

func TestAutomationRoleCanReadEC2ServiceQuotas(t *testing.T) {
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

	for _, action := range ec2ServiceQuotaReadActions {
		if !automationEffectiveAllows(stmts, action) {
			t.Errorf("automation role cannot call %s (missing from the permissions boundary or an attached policy)", action)
		}
	}
}
