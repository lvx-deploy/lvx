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

import (
	"strings"
	"testing"
)

func TestAutomationRolePermissionsIncludesNetworkMutations(t *testing.T) {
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
	if len(stmts) == 0 {
		t.Fatal("expected statements")
	}

	foundModifyVpc := false
	foundCreateSubnetManage := false
	foundCreateALB := false
	for _, stmt := range stmts {
		if stmt.Sid != "EC2ManageTagged" {
			continue
		}
		for _, action := range stmt.Action {
			switch action {
			case "ec2:ModifyVpcAttribute":
				foundModifyVpc = true
			case "ec2:CreateSubnet":
				foundCreateSubnetManage = true
			}
		}
	}
	for _, stmt := range stmts {
		for _, action := range stmt.Action {
			if action == "elasticloadbalancing:CreateLoadBalancer" {
				foundCreateALB = true
			}
		}
	}
	if !foundModifyVpc {
		t.Fatal("expected ec2:ModifyVpcAttribute in EC2ManageTagged")
	}
	if !foundCreateSubnetManage {
		t.Fatal("expected ec2:CreateSubnet in EC2ManageTagged")
	}
	foundCreateNatGatewayManage := false
	for _, stmt := range stmts {
		if stmt.Sid != "EC2ManageTagged" || stmt.Policy != "LvxDeployPolicyNetwork" {
			continue
		}
		for _, action := range stmt.Action {
			if action == "ec2:CreateNatGateway" {
				foundCreateNatGatewayManage = true
			}
		}
	}
	if !foundCreateNatGatewayManage {
		t.Fatal("expected ec2:CreateNatGateway in LvxDeployPolicyNetwork EC2ManageTagged")
	}
	foundRunInstancesManage := false
	for _, stmt := range stmts {
		if stmt.Policy == "LvxDeployPolicyNetwork" && stmt.Sid == "EC2ManageTagged" {
			for _, action := range stmt.Action {
				if action == "ec2:RunInstances" {
					foundRunInstancesManage = true
				}
			}
		}
	}
	if !foundRunInstancesManage {
		t.Fatal("expected ec2:RunInstances in LvxDeployPolicyNetwork EC2ManageTagged")
	}
	if !strings.Contains(IAMStackYAML, "launch-template/*") {
		t.Fatal("expected launch-template/* in RunInstances dependency ARNs")
	}
	if !foundCreateALB {
		t.Fatal("expected elasticloadbalancing:CreateLoadBalancer in deploy permissions")
	}

	foundDeleteBucket := false
	for _, stmt := range stmts {
		if stmt.Policy != "LvxDeployPolicyPlatform" || stmt.Sid != "S3ProjectBucket" {
			continue
		}
		for _, action := range stmt.Action {
			if action == "s3:DeleteBucket" {
				foundDeleteBucket = true
			}
		}
	}
	if !foundDeleteBucket {
		t.Fatal("expected s3:DeleteBucket in LvxDeployPolicyPlatform S3ProjectBucket")
	}

	foundTagInstanceProfile := false
	for _, stmt := range stmts {
		if stmt.Policy != "LvxDeployPolicyCore" || stmt.Sid != "IAMSessionRolesManage" {
			continue
		}
		for _, action := range stmt.Action {
			if action == "iam:TagInstanceProfile" {
				foundTagInstanceProfile = true
			}
		}
	}
	if !foundTagInstanceProfile {
		t.Fatal("expected iam:TagInstanceProfile in LvxDeployPolicyCore IAMSessionRolesManage")
	}

	foundImageArtifactCreateTags := false
	for _, stmt := range stmts {
		if stmt.Policy != "LvxDeployPolicyNetwork" || stmt.Sid != "EC2ProjectImageArtifacts" {
			continue
		}
		for _, action := range stmt.Action {
			if action == "ec2:CreateTags" {
				foundImageArtifactCreateTags = true
			}
		}
	}
	if !foundImageArtifactCreateTags {
		t.Fatal("expected ec2:CreateTags in LvxDeployPolicyNetwork EC2ProjectImageArtifacts")
	}
	if !strings.Contains(IAMStackYAML, "snapshot/*") {
		t.Fatal("expected snapshot/* in EC2ProjectImageArtifacts resources")
	}
}

func TestAutomationRoleModifySubnetAttributeIsNotResourceTagGatedOnly(t *testing.T) {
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
		if !statementsAllowAction(stmts, []string{policy}, "ec2:ModifySubnetAttribute", true) {
			t.Errorf("%s: ec2:ModifySubnetAttribute must be allowed without an aws:ResourceTag condition", policy)
		}
	}
}

func TestAutomationRolePermissionsPolicyCoverage(t *testing.T) {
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
	seen := map[string]struct{}{}
	for _, stmt := range stmts {
		seen[stmt.Policy] = struct{}{}
	}
	for _, want := range []string{
		"LvxDeployBoundaryPolicy",
		"LvxDeployPolicyCore",
		"LvxDeployPolicyNetwork",
		"LvxDeployPolicyPlatform",
	} {
		if _, ok := seen[want]; !ok {
			t.Fatalf("missing policy %q", want)
		}
	}
}

func TestAutomationRoleCloudWatchLogStreamResourceCoverage(t *testing.T) {
	t.Parallel()

	expanded := ExpandCFNTemplateString(IAMStackYAML, map[string]string{
		"AWS::AccountId": "123456789012",
		"ProjectID":      "prj-test1234",
		"AWSRegion":      "us-west-2",
	})
	streamARN := "arn:aws:logs:us-west-2:123456789012:log-group:/lvx-deploy/prj-test1234/*:log-stream:*"
	if count := strings.Count(expanded, streamARN); count != 2 {
		t.Fatalf("project log-stream ARN appears %d times, want boundary and platform policy", count)
	}
}

func TestAutomationRoleWAFManagedRuleDependency(t *testing.T) {
	t.Parallel()

	expanded := ExpandCFNTemplateString(IAMStackYAML, map[string]string{
		"AWS::AccountId": "123456789012",
		"AWS::Partition": "aws",
		"ProjectID":      "prj-test1234",
		"AWSRegion":      "us-west-2",
	})
	for _, want := range []string{
		"Sid: WAFv2UseManagedRules",
		"wafv2:CreateWebACL",
		"wafv2:UpdateWebACL",
		"arn:aws:wafv2:us-west-2:123456789012:regional/managedruleset/*/*",
	} {
		if !strings.Contains(expanded, want) {
			t.Fatalf("bootstrap policy missing WAF managed-rule dependency %q", want)
		}
	}
}

func TestAutomationRoleWAFALBAssociationDependencyIsProjectScoped(t *testing.T) {
	t.Parallel()

	expanded := ExpandCFNTemplateString(IAMStackYAML, map[string]string{
		"AWS::AccountId": "123456789012",
		"AWS::Partition": "aws",
		"ProjectID":      "prj-test1234",
		"AWSRegion":      "us-west-2",
	})
	for _, want := range []string{
		"Sid: ELBv2SetWebACL",
		"elasticloadbalancing:SetWebACL",
		"arn:aws:elasticloadbalancing:us-west-2:123456789012:loadbalancer/app/lvx-prj-test1234-*/*",
	} {
		if !strings.Contains(expanded, want) {
			t.Fatalf("bootstrap policy missing project-scoped WAF ALB dependency %q", want)
		}
	}
}

func TestExpandCFNTemplateString(t *testing.T) {
	t.Parallel()

	got := ExpandCFNTemplateString(`arn:aws:s3:::lvx-deploy-${AWS::AccountId}-${AWSRegion}-${ProjectID}`, map[string]string{
		"AWS::AccountId": "111",
		"AWSRegion":      "us-east-1",
		"ProjectID":      "prj-abcd1234",
	})
	if !strings.Contains(got, "111") || !strings.Contains(got, "prj-abcd1234") {
		t.Fatalf("unexpected expansion: %q", got)
	}
}
