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

package preflight

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"lvx-deploy/internal/cloudbootstrap"
	"lvx-deploy/internal/defaults"
	"lvx-deploy/internal/deploy"
	"lvx-deploy/internal/lvxauth/build"
	"lvx-deploy/internal/types/plan"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	ec2types "github.com/aws/aws-sdk-go-v2/service/ec2/types"
	"github.com/aws/aws-sdk-go-v2/service/ecr"
	ecrtypes "github.com/aws/aws-sdk-go-v2/service/ecr/types"
	awstypes "github.com/aws/smithy-go"
)

func ok(name, detail string) PreflightResult {
	return PreflightResult{Name: name, Status: "OK", Detail: detail}
}
func warn(name, detail string) PreflightResult {
	return PreflightResult{Name: name, Status: "WARN", Detail: detail}
}
func skip(name, detail string) PreflightResult {
	return PreflightResult{Name: name, Status: "SKIP", Detail: detail}
}
func fail(name string, err error) PreflightResult {
	cr := PreflightResult{Name: name, Status: "FAIL", Detail: err.Error()}
	var ae awstypes.APIError
	if errors.As(err, &ae) {
		cr.ErrCode = ae.ErrorCode()
	}
	return cr
}
func failWithFix(name string, err error, fix string) PreflightResult {
	cr := PreflightResult{Name: name, Status: "FAIL", Detail: err.Error(), Fix: fix}
	var ae awstypes.APIError
	if errors.As(err, &ae) {
		cr.ErrCode = ae.ErrorCode()
	}
	return cr
}
func warnWithFix(name, detail, fix string) PreflightResult {
	return PreflightResult{Name: name, Status: "WARN", Detail: detail, Fix: fix}
}

// checkProjectAccount verifies deploy-role credentials target the bootstrapped project account.
func checkProjectAccount(expected, actual string) PreflightResult {
	if expected == "" {
		return fail("Project Account", fmt.Errorf("project is not bootstrapped to a cloud provider account; run `lvx project bootstrap`"))
	}
	if actual == "" {
		return fail("Project Account", errors.New("could not resolve AWS account from credentials"))
	}
	if expected == actual {
		return ok("Project Account", fmt.Sprintf("Account %s matches bootstrapped account", actual))
	}
	fix := fmt.Sprintf(
		"Your AWS credentials are for account %s, but this project is bootstrapped to account %s.\n\n"+
			"Recommended fix:\n"+
			"  Switch to the AWS profile for account %s (check .lvx-deploy/local.yaml, lvx-plan.yaml,\n"+
			"  or AWS_PROFILE), run `aws sso login`, then retry",
		actual, expected, expected,
	)
	return failWithFix("Project Account",
		fmt.Errorf("Credential account %s does not match bootstrapped account %s", actual, expected),
		fix,
	)
}

func isAccessDenied(err error) bool {
	var ae awstypes.APIError
	if errors.As(err, &ae) {
		code := ae.ErrorCode()
		return code == "AccessDenied" || code == "UnauthorizedOperation" || code == "AccessDeniedException"
	}
	return false
}

func checkOperatorAccess(operatorPrincipalARN string, stateOperatorRoleARNs []string) PreflightResult {
	stateOperatorRoleARNs = cloudbootstrap.NormalizeOperatorRoleARNs(stateOperatorRoleARNs)
	operatorPrincipalARN = strings.TrimSpace(operatorPrincipalARN)
	if len(stateOperatorRoleARNs) == 0 {
		return skip("Operator Access", "operator role not recorded in state; run `lvx project bootstrap`")
	}
	if operatorPrincipalARN == "" {
		return fail("Operator Access", fmt.Errorf("could not resolve IAM principal for your AWS login"))
	}
	if cloudbootstrap.OperatorAccessAllowed(operatorPrincipalARN, stateOperatorRoleARNs) {
		return ok("Operator Access", "AWS login matches a project operator role")
	}
	return failWithFix("Operator Access",
		fmt.Errorf("login principal %q is not trusted for this project", operatorPrincipalARN),
		"Ask your AWS admin for SSO access to a project operator role listed in lvx-state.yaml, or log in with the correct profile")
}

func checkOperatorRoleConfig(planOperatorRoles, stateOperatorRoleARNs []string) PreflightResult {
	planOperatorRoles = normalizeOperatorRoleList(planOperatorRoles)
	stateOperatorRoleARNs = normalizeOperatorRoleList(stateOperatorRoleARNs)
	if len(planOperatorRoles) == 0 {
		return skip("Operator Role Config", "provider.aws.operator_roles not set in plan")
	}
	if len(stateOperatorRoleARNs) == 0 {
		return skip("Operator Role Config", "operator roles not recorded in state; run `lvx project bootstrap`")
	}
	if cloudbootstrap.OperatorRoleARNsEqual(planOperatorRoles, stateOperatorRoleARNs) {
		return ok("Operator Role Config", "plan operator roles match bootstrapped operator roles")
	}
	return warnWithFix("Operator Role Config",
		fmt.Sprintf("plan operator roles differ from bootstrapped operator_role_arns (plan=%d, state=%d)", len(planOperatorRoles), len(stateOperatorRoleARNs)),
		"Run `lvx project bootstrap` to apply provider.aws.operator_roles to the automation role trust policy")
}

func normalizeOperatorRoleList(roles []string) []string {
	return cloudbootstrap.NormalizeOperatorRoleARNs(roles)
}

// smVerifyFunc checks whether an AWS Secrets Manager secret identified by ARN is
// accessible. Injected into checkDockerHubCredentials so it can be unit-tested
// without a real AWS call.
// checkDockerHubCredentials verifies Docker Hub credentials needed for image builds
// (runtime pull-through cache) using the following priority:
//  1. If a credentials secret ARN is recorded in state and is accessible, that is
//     sufficient - the token env var is not required.
//  2. Otherwise, both username (from plan) and token must be present to allow the
//     next deploy to create the secret.
func checkDockerHubCredentials(ctx context.Context, smVerify smVerifyFunc, username, secretARN, tokenEnv, dockerHubToken string, needsDockerHub bool) PreflightResult {
	if !needsDockerHub {
		return skip("Docker Hub Credentials", "no image build required")
	}
	if tokenEnv == "" {
		tokenEnv = plan.EnvVarDockerHubToken
	}
	if secretARN != "" {
		if err := smVerify(ctx, secretARN); err != nil {
			fix := "LVX Deploy found a DockerHub credentials secret ARN in state, but could not access\n" +
				"it in AWS Secrets Manager.\n\n" +
				"Recommended fix:\n" +
				"  Confirm the secret still exists and your AWS identity can read it, or\n" +
				"  reconfigure DockerHub credentials by setting " + tokenEnv + " and running\n" +
				"  deploy/preflight again"
			return failWithFix("Docker Hub Credentials", errors.New("Stored secret is missing or inaccessible"), fix)
		}
		return ok("Docker Hub Credentials", "Secrets Manager credential is configured")
	}
	// No secret in state - need username + token so the next deploy can create one.
	if username == "" {
		fix := "Docker Hub credentials are required for image builds (runtime pull-through cache).\n\n" +
			"LVX Deploy could not find an existing DockerHub credentials secret in state, and no\n" +
			"DockerHub username is configured.\n\n" +
			"Recommended fix:\n" +
			"  Add Docker Hub credentials to your project plan, set " + tokenEnv + ",\n" +
			"  then run `lvx preflight` again\n\n" +
			"  lvx credentials add dockerhub --username <your-username>"
		return failWithFix("Docker Hub Credentials", errors.New("DockerHub username is missing"), fix)
	}
	if dockerHubToken == "" {
		fix := "Docker Hub credentials are required for image builds (runtime pull-through cache).\n\n" +
			"LVX Deploy could not find an existing DockerHub credentials secret in state, and\n" +
			tokenEnv + " is not set.\n\n" +
			"Recommended fix:\n" +
			"  Set " + tokenEnv + " in your shell, then run `lvx preflight` again\n\n" +
			"  export " + tokenEnv + "=<your-dockerhub-pat>"
		return failWithFix("Docker Hub Credentials", errors.New(tokenEnv+" is missing"), fix)
	}
	return ok("Docker Hub Credentials", "Ready to create Secrets Manager credential")
}

// ecrPullThroughAPI is the ECR subset needed for the pull-through cache preflight check.
type ecrPullThroughAPI interface {
	DescribePullThroughCacheRules(ctx context.Context, params *ecr.DescribePullThroughCacheRulesInput, optFns ...func(*ecr.Options)) (*ecr.DescribePullThroughCacheRulesOutput, error)
}

// checkECRPullThroughCache verifies ECR pull-through cache permissions and that the rule's
// Docker Hub credential ARN matches the secret recorded in project state.
func checkECRPullThroughCache(ctx context.Context, ecrClient ecrPullThroughAPI, smVerify smVerifyFunc, projectID, dockerHubSecretARN string, needsImageBuild bool) PreflightResult {
	if !needsImageBuild {
		return skip("ECR Pull-Through Cache", "no image build required")
	}
	prefix := defaults.RuntimePullThroughCacheRulePrefix(projectID)
	out, err := ecrClient.DescribePullThroughCacheRules(ctx, &ecr.DescribePullThroughCacheRulesInput{
		EcrRepositoryPrefixes: []string{prefix},
	})
	if err != nil {
		var notFound *ecrtypes.PullThroughCacheRuleNotFoundException
		if errors.As(err, &notFound) {
			return ok("ECR Pull-Through Cache", "rule will be created on deploy")
		}
		if isAccessDenied(err) {
			fix := "Image builds require ECR pull-through cache permissions.\n\n" +
				"Recommended fix:\n" +
				"  Add ecr:DescribePullThroughCacheRules, ecr:CreatePullThroughCacheRule,\n" +
				"  and ecr:UpdatePullThroughCacheRule to the IAM user or role behind your\n" +
				"  AWS profile, then run `lvx preflight` again"
			return failWithFix("ECR Pull-Through Cache", err, fix)
		}
		return fail("ECR Pull-Through Cache", err)
	}

	if dockerHubSecretARN == "" {
		return ok("ECR Pull-Through Cache", "DescribePullThroughCacheRules permitted")
	}

	var ruleARN string
	if out != nil {
		for _, rule := range out.PullThroughCacheRules {
			if aws.ToString(rule.EcrRepositoryPrefix) == prefix {
				ruleARN = strings.TrimSpace(aws.ToString(rule.CredentialArn))
				break
			}
		}
	}

	if ruleARN == "" {
		return ok("ECR Pull-Through Cache", "rule will be created on deploy")
	}

	if err := smVerify(ctx, ruleARN); err != nil {
		fix := "ECR pull-through cache references a Docker Hub secret that is missing or\n" +
			"inaccessible in AWS Secrets Manager.\n\n" +
			"Recommended fix:\n" +
			"  Run `lvx deploy` to reconcile the pull-through cache rule with the\n" +
			"  current project credentials"
		return failWithFix("ECR Pull-Through Cache", errors.New("Pull-through cache credential secret is missing or inaccessible"), fix)
	}

	if ruleARN != strings.TrimSpace(dockerHubSecretARN) {
		fix := "ECR pull-through cache references a stale Docker Hub secret ARN.\n\n" +
			"Recommended fix:\n" +
			"  Run `lvx deploy` to reconcile the pull-through cache rule with the\n" +
			"  current project credentials"
		return failWithFix("ECR Pull-Through Cache", errors.New("Pull-through cache credential ARN does not match project state"), fix)
	}

	return ok("ECR Pull-Through Cache", "Pull-through cache credentials aligned")
}

// checkHuggingFaceCredentials verifies that the project has the Hugging Face credentials
// needed to stage models, using the following priority:
//  1. If a credentials secret ARN is recorded in state and is accessible, that is
//     sufficient - the token env var is not required.
//  2. Otherwise, the token env var must be set to allow the next deploy to create the secret.
func checkHuggingFaceCredentials(ctx context.Context, smVerify smVerifyFunc, secretARN, tokenEnv, token string, needsStaging bool) PreflightResult {
	if !needsStaging {
		return skip("Hugging Face Credentials", "no model staging required")
	}
	if tokenEnv == "" {
		tokenEnv = plan.EnvVarHuggingFaceToken
	}
	if secretARN != "" {
		if err := smVerify(ctx, secretARN); err != nil {
			fix := "LVX Deploy found a Hugging Face credentials secret ARN in state, but could not access\n" +
				"it in AWS Secrets Manager.\n\n" +
				"Recommended fix:\n" +
				"  Confirm the secret still exists and your AWS identity can read it, or\n" +
				"  reconfigure Hugging Face credentials by setting " + tokenEnv + " and running\n" +
				"  deploy/preflight again"
			return failWithFix("Hugging Face Credentials", errors.New("Stored secret is missing or inaccessible"), fix)
		}
		return ok("Hugging Face Credentials", "Secrets Manager credential is configured")
	}
	if token == "" {
		fix := "Hugging Face authentication is enabled in your project plan, but " + tokenEnv + " is not set\n" +
			"and no existing Hugging Face credentials secret was found in state.\n\n" +
			"Recommended fix:\n" +
			"  export " + tokenEnv + "=<your-hf-token>\n\n" +
			"Then run `lvx preflight` again"
		return failWithFix("Hugging Face Credentials", errors.New(tokenEnv+" is missing"), fix)
	}
	return ok("Hugging Face Credentials", "Ready to create Secrets Manager credential")
}

type stagingRouteTableAPI interface {
	DescribeRouteTables(ctx context.Context, params *ec2.DescribeRouteTablesInput, optFns ...func(*ec2.Options)) (*ec2.DescribeRouteTablesOutput, error)
	DescribeSubnets(ctx context.Context, params *ec2.DescribeSubnetsInput, optFns ...func(*ec2.Options)) (*ec2.DescribeSubnetsOutput, error)
}

// checkStagingSubnetInternetRoute verifies the staging worker subnet can reach the internet
// via an IGW or NAT gateway default route.
func checkStagingSubnetInternetRoute(ctx context.Context, ec2c stagingRouteTableAPI, subnetID string) PreflightResult {
	if subnetID == "" {
		return skip("Staging Subnet Internet", "no staging subnet in state")
	}

	out, err := ec2c.DescribeRouteTables(ctx, &ec2.DescribeRouteTablesInput{
		Filters: []ec2types.Filter{
			{Name: aws.String("association.subnet-id"), Values: []string{subnetID}},
		},
	})
	if err != nil {
		return fail("Staging Subnet Internet", err)
	}

	var routes []ec2types.Route
	if len(out.RouteTables) > 0 {
		routes = out.RouteTables[0].Routes
	} else {
		vpcOut, err := ec2c.DescribeSubnets(ctx, &ec2.DescribeSubnetsInput{
			SubnetIds: []string{subnetID},
		})
		if err != nil {
			return fail("Staging Subnet Internet", err)
		}
		if len(vpcOut.Subnets) == 0 {
			return fail("Staging Subnet Internet", fmt.Errorf("subnet %s not found", subnetID))
		}
		vpcID := aws.ToString(vpcOut.Subnets[0].VpcId)
		mainOut, err := ec2c.DescribeRouteTables(ctx, &ec2.DescribeRouteTablesInput{
			Filters: []ec2types.Filter{
				{Name: aws.String("vpc-id"), Values: []string{vpcID}},
				{Name: aws.String("association.main"), Values: []string{"true"}},
			},
		})
		if err != nil {
			return fail("Staging Subnet Internet", err)
		}
		if len(mainOut.RouteTables) > 0 {
			routes = mainOut.RouteTables[0].Routes
		}
	}

	for _, route := range routes {
		if aws.ToString(route.DestinationCidrBlock) != "0.0.0.0/0" {
			continue
		}
		if route.GatewayId != nil && strings.HasPrefix(aws.ToString(route.GatewayId), "igw-") {
			return ok("Staging Subnet Internet", fmt.Sprintf("Subnet %s has IGW route", subnetID))
		}
		if route.NatGatewayId != nil && strings.TrimSpace(aws.ToString(route.NatGatewayId)) != "" {
			return ok("Staging Subnet Internet", fmt.Sprintf("Subnet %s has NAT route", subnetID))
		}
	}

	fix := fmt.Sprintf(
		"Staging workers launch in public subnet %s, but it has no 0.0.0.0/0 route to an\n"+
			"Internet Gateway or NAT gateway. Workers cannot reach S3, CloudWatch, or ECR.\n\n"+
			"Recommended fix:\n"+
			"  Run `lvx deploy` after repairing network routing, or recreate the public route\n"+
			"  table and associate your public subnets with an IGW default route",
		subnetID,
	)
	return failWithFix(
		"Staging Subnet Internet",
		fmt.Errorf("subnet %s has no internet default route", subnetID),
		fix,
	)
}

func checkLvxAuth(images []plan.Image) PreflightResult {
	const name = "Auth Sidecar"
	architectures, err := deploy.RequiredLvxAuthArchitectures(images)
	if err != nil {
		return fail(name, err)
	}
	if err := build.Verify(architectures); err != nil {
		if build.Embedded {
			return failWithFix(name, err, "Reinstall a release that includes lvx-auth for the target architecture.")
		}
		return failWithFix(name, err, "Install Go and run this development build from the LVX Deploy checkout, or use a standalone release.")
	}
	if build.Embedded {
		return ok(name, "Verified embedded lvx-auth for Linux "+strings.Join(architectures, ", "))
	}
	return ok(name, "Go and the lvx-auth source are available")
}
