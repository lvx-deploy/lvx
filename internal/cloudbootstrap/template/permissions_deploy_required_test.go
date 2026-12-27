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

// deployRequiredActions lists IAM actions the AWS deploy orchestrator may call
// using the LvxDeployAutomationRole (not ephemeral worker inline policies).
// Keep aligned with deploy step implementations under internal/deploy/providers/aws/.
var deployRequiredActions = []struct {
	action string
	note   string
}{
	// Network foundation + edge
	{"ec2:CreateVpc", "network foundation"},
	{"ec2:ModifySubnetAttribute", "network public IPv4 auto-assignment"},
	{"ec2:DisassociateRouteTable", "network delete route table associations"},
	{"ec2:DeleteRouteTable", "network delete route tables"},
	{"ec2:DeleteSubnet", "network delete subnets"},
	{"ec2:DetachInternetGateway", "network delete IGW"},
	{"ec2:DeleteInternetGateway", "network delete IGW"},
	{"ec2:DeleteVpc", "network delete VPC"},
	{"ec2:DeleteSecurityGroup", "network delete security groups"},
	{"ec2:DeleteNatGateway", "network edge NAT delete"},
	{"ec2:ReleaseAddress", "network edge EIP release"},
	{"ec2:CreateNatGateway", "network edge NAT"},
	{"ec2:AllocateAddress", "network edge EIP"},
	{"elasticloadbalancing:CreateLoadBalancer", "network edge ALB"},
	{"elasticloadbalancing:CreateListener", "network edge HTTP listener"},
	{"wafv2:CreateWebACL", "network edge WAF"},
	{"wafv2:AssociateWebACL", "network edge WAF ALB association"},
	{"elasticloadbalancing:SetWebACL", "network edge WAF ALB association dependency"},

	// Staging workers (deploy role launches EC2; workers carry inline policies)
	{"ec2:RunInstances", "staging + service instances"},
	{"iam:TagInstanceProfile", "worker + service instance profiles"},

	// Service
	{"ec2:CreateLaunchTemplate", "service LT"},
	{"ec2:CreateLaunchTemplateVersion", "service LT update / AMI drift"},
	{"autoscaling:CreateAutoScalingGroup", "service ASG"},
	{"autoscaling:PutScalingPolicy", "service ASG concurrency autoscaling"},
	{"autoscaling:DeletePolicy", "service ASG fixed-size policy cleanup"},
	{"autoscaling:DescribePolicies", "service ASG scaling policy audit"},
	{"autoscaling:AttachLoadBalancerTargetGroups", "service ASG TG reconcile"},
	{"autoscaling:DetachLoadBalancerTargetGroups", "service TG replace"},
	{"elasticloadbalancing:CreateTargetGroup", "service TG"},
	{"elasticloadbalancing:CreateRule", "bootstrap + endpoint listener rules"},
	{"elasticloadbalancing:Describe*", "service bootstrap wait (DescribeTargetHealth)"},

	// Endpoint (HTTPS path)
	{"acm:RequestCertificate", "endpoint TLS"},
	{"elasticloadbalancing:AddListenerCertificates", "endpoint HTTPS listener"},
	{"elasticloadbalancing:RemoveListenerCertificates", "endpoint cert release"},

	// Keys + credentials + platform
	{"secretsmanager:CreateSecret", "keys + credentials"},
	{"secretsmanager:PutSecretValue", "keys rotate + credentials"},
	{"ecr:CreatePullThroughCacheRule", "project credentials deploy"},
	{"ecr:DescribeRepositoryCreationTemplates", "runtime cache template inspection"},

	{"ecr:GetLifecyclePolicy", "runtime cache policy inspection"},
	{"ecr:PutLifecyclePolicy", "runtime cache policy adoption"},

	{"s3:PutObject", "auth manifests + staging bucket"},

	// Auth sidecar reload (best-effort after key/endpoint sync)
	{"ssm:SendCommand", "lvx-auth SSM reload"},
	{"ssm:GetCommandInvocation", "cutover auth readiness acknowledgement"},

	// Project shell delete (deploy role)
	{"s3:DeleteBucket", "project shell delete"},
	{"iam:DeleteRole", "worker + service IAM cleanup"},
	{"ecr:ListImages", "project runtime cache cleanup"},
	{"ecr:BatchDeleteImage", "project runtime cache cleanup"},
	{"ecr:DeleteRepository", "project runtime cache cleanup"},

	// Image delete (tag untagged build snapshots, then deregister AMI + delete snapshots)
	{"ec2:CreateTags", "image delete pre-tag AMI/snapshots (EC2ProjectImageArtifacts)"},
	{"ec2:DeregisterImage", "image delete deregister AMI"},
	{"ec2:DeleteSnapshot", "image delete root snapshot"},
}

func TestAutomationRolePermissionsCoverDeployOrchestratorActions(t *testing.T) {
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
		if !statementsAllowAction(stmts, automationIdentityPolicies, req.action, false) {
			t.Errorf("deploy role missing %s (%s)", req.action, req.note)
		}
	}
}

func TestDeployBoundaryAllowsRunInstancesLaunchTemplateDependency(t *testing.T) {
	t.Parallel()

	if !strings.Contains(IAMStackYAML, "launch-template/*") {
		t.Fatal("bootstrap template must grant RunInstances on launch-template/* (ASG dry-run)")
	}

	vars := map[string]string{
		"AWS::AccountId": "123456789012",
		"ProjectID":      "prj-test1234",
		"AWSRegion":      "us-west-2",
	}
	expanded := ExpandCFNTemplateString(IAMStackYAML, vars)
	if !strings.Contains(expanded, "arn:aws:ec2:us-west-2:123456789012:launch-template/*") {
		t.Fatal("expected expanded boundary/network RunInstances deps to include launch-template ARN")
	}
}
