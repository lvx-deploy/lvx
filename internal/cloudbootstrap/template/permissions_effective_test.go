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

// cascadeDeleteActions are IAM calls on the automation role during full project teardown
// (services, edge, workers, platform) beyond foundation network EC2.
var cascadeDeleteActions = []struct {
	action string
	note   string
}{
	{"ec2:TerminateInstances", "staging drain + worker heartbeat"},
	{"autoscaling:DeleteAutoScalingGroup", "service delete"},
	{"elasticloadbalancing:DeleteRule", "endpoint + bootstrap listener rules"},
	{"logs:DeleteLogGroup", "service + worker + project shell logs"},
	{"logs:DeleteLogStream", "per-model staging log cleanup"},
	{"secretsmanager:DeleteSecret", "keys + credentials delete"},
	{"s3:DeleteObject", "empty project bucket"},
	{"s3:DeleteObjects", "empty project bucket (batch)"},
	{"iam:RemoveRoleFromInstanceProfile", "worker + service IAM delete"},
	{"iam:DeleteInstanceProfile", "worker + service IAM delete"},
	{"iam:DetachRolePolicy", "worker + service IAM delete"},
	{"iam:DeleteRolePolicy", "worker inline policy delete"},
	{"iam:ListAttachedRolePolicies", "IAM delete discovery"},
	{"iam:ListRolePolicies", "IAM delete discovery"},
	{"acm:DeleteCertificate", "endpoint cert cleanup"},
	{"ec2:DeleteLaunchTemplate", "service delete"},
}

func TestAutomationRoleEffectiveAllowsCascadeDelete(t *testing.T) {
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

	for _, req := range cascadeDeleteActions {
		if !automationEffectiveAllows(stmts, req.action) {
			t.Errorf("automation role effective deny (boundary ∩ identity): %s (%s)", req.action, req.note)
		}
	}
}

func TestAutomationRoleEffectiveAllowsDeployRequired(t *testing.T) {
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

	for _, req := range deployRequiredActions {
		if !automationEffectiveAllows(stmts, req.action) {
			t.Errorf("automation role effective deny: %s (%s)", req.action, req.note)
		}
	}
}

func TestAutomationRoleCannotManageRepositoryCreationTemplates(t *testing.T) {
	t.Parallel()
	stmts, err := AutomationRolePermissions(IAMStackYAML, map[string]string{
		"AWS::AccountId": "123456789012",
		"ProjectID":      "prj-test1234",
		"AWSRegion":      "us-west-2",
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, action := range []string{
		"ecr:CreateRepositoryCreationTemplate",
		"ecr:UpdateRepositoryCreationTemplate",
		"ecr:DeleteRepositoryCreationTemplate",
		"ecr:CreateRepository",
	} {
		if automationEffectiveAllows(stmts, action) {
			t.Errorf("bootstrap operator action %s granted to the automation role", action)
		}
	}
}
