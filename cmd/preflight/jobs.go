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
	"fmt"
	"os"

	"lvx-deploy/internal/cloudbootstrap"
	"lvx-deploy/internal/defaults"
	"lvx-deploy/internal/deploy/providers/aws/pullthrough"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/plan"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	"github.com/aws/aws-sdk-go-v2/service/ecr"
	"github.com/aws/aws-sdk-go-v2/service/sts"
)

const (
	preflightGroupCloudBootstrap    = "Cloud bootstrap"
	preflightGroupAuthentication    = "Authentication"
	preflightGroupStagingRegistries = "Staging credentials & registries"
	preflightGroupNetworkReadiness  = "Network readiness"
	preflightGroupEC2Capacity       = "EC2 capacity"
)

type preflightJob struct {
	group string
	name  string
	fn    func(context.Context) PreflightResult
}

type awsPreflightDeps struct {
	accountID string
	ec2c      *ec2.Client
	ecrc      *ecr.Client
	cfg       aws.Config
}

type smVerifyFunc func(ctx context.Context, arn string) error

// buildAWSPreflightJobs returns readiness checks in stable order.
func buildAWSPreflightJobs(pc preflightContext, deps awsPreflightDeps, smVerify smVerifyFunc) []preflightJob {
	jobs := buildCorePreflightJobs(pc)
	jobs = append(jobs, buildReadinessPreflightJobs(pc, deps, smVerify)...)
	return jobs
}

func buildCorePreflightJobs(pc preflightContext) []preflightJob {
	return []preflightJob{
		{
			group: preflightGroupCloudBootstrap,
			name:  "Cloud provider account bootstrapping",
			fn: func(context.Context) PreflightResult {
				if !cloudbootstrap.BootstrapIsComplete(pc.Binding) {
					fix := "Run `lvx project bootstrap` to refresh the CloudFormation IAM stack for this project"
					if pc.HasPendingDeployWork {
						return failWithFix("Cloud provider account bootstrapping", fmt.Errorf("Cloud bootstrap metadata is incomplete"), fix)
					}
					return warnWithFix("Cloud provider account bootstrapping", "cloud bootstrap metadata is incomplete", fix)
				}
				return ok("Cloud provider account bootstrapping", "account and deploy/runtime roles recorded in state")
			},
		},
		{
			group: preflightGroupCloudBootstrap,
			name:  "Cloud bootstrap template",
			fn: func(context.Context) PreflightResult {
				if cloudbootstrap.BootstrapTemplateIsCurrent(pc.Binding) {
					return ok("Cloud bootstrap template", fmt.Sprintf("Template version %s is current", pc.Binding.TemplateVersion))
				}
				detail := fmt.Sprintf("Cloud bootstrap template version %q is older than current version %q", pc.Binding.TemplateVersion, cloudbootstrap.BootstrapTemplateVersion)
				fix := "Run `lvx project bootstrap` to update deploy/runtime IAM permissions for this project"
				if pc.HasPendingDeployWork {
					return failWithFix("Cloud bootstrap template", fmt.Errorf("%s", detail), fix)
				}
				return warnWithFix("Cloud bootstrap template", detail, fix)
			},
		},
		{
			group: preflightGroupCloudBootstrap,
			name:  "Operator Role Config",
			fn: func(context.Context) PreflightResult {
				return checkOperatorRoleConfig(pc.PlanOperatorRoles, pc.Binding.OperatorRoleARNs)
			},
		},
		{
			group: preflightGroupCloudBootstrap,
			name:  "Operator Access",
			fn: func(context.Context) PreflightResult {
				return checkOperatorAccess(pc.OperatorPrincipalARN, pc.Binding.OperatorRoleARNs)
			},
		},
		{
			group: preflightGroupCloudBootstrap,
			name:  "Automation Role",
			fn: func(context.Context) PreflightResult {
				if pc.Binding.AutomationRoleARN == "" {
					return fail("Automation Role", fmt.Errorf("automation role ARN missing from state"))
				}
				return ok("Automation Role", "LvxDeployAutomationRole assumed for preflight checks")
			},
		},
		{
			group: preflightGroupCloudBootstrap,
			name:  "Session Role",
			fn: func(context.Context) PreflightResult {
				if pc.Binding.SessionRoleARN == "" || pc.Binding.SessionInstanceProfileARN == "" {
					fix := "Run `lvx project bootstrap` to record the session role and profile in state"
					if pc.HasServiceDeployWork {
						return failWithFix("Session Role", fmt.Errorf("session role/profile missing from state"), fix)
					}
					return warn("Session Role", "session role/profile missing from state; run `lvx project bootstrap`")
				}
				return ok("Session Role", "LvxDeploySessionRole and LvxDeploySessionProfile recorded in state")
			},
		},
		{
			group: preflightGroupAuthentication,
			name:  "Identity",
			fn: func(context.Context) PreflightResult {
				if pc.AccountID == "" {
					return fail("Identity", fmt.Errorf("Missing account in GetCallerIdentity"))
				}
				return ok("Identity", "STS GetCallerIdentity via automation role allowed")
			},
		},
		{
			group: preflightGroupAuthentication,
			name:  "Project Account",
			fn: func(context.Context) PreflightResult {
				return checkProjectAccount(pc.Binding.AccountID, pc.AccountID)
			},
		},
	}
}

func buildReadinessPreflightJobs(pc preflightContext, deps awsPreflightDeps, smVerify smVerifyFunc) []preflightJob {
	tokenEnv := plan.EnvVarDockerHubToken
	dockerHubSecret := pc.DockerHubSecretARN
	if pc.DockerHubCredentialAction == common.ActionCreate || pc.DockerHubCredentialAction == common.ActionUpdate {
		dockerHubSecret = "" // Validate credentials that deploy will apply.
	}
	hfTokenEnv := plan.EnvVarHuggingFaceToken

	var jobs []preflightJob
	if needsDockerHubCredentialCheck(pc) {
		jobs = append(jobs, preflightJob{
			group: preflightGroupStagingRegistries,
			name:  "Docker Hub Credentials",
			fn: func(ctx context.Context) PreflightResult {
				return checkDockerHubCredentials(ctx, smVerify, pc.DockerHubUsername, dockerHubSecret, tokenEnv, os.Getenv(tokenEnv), true)
			},
		})
	}
	if needsHuggingFaceCredentialCheck(pc) {
		jobs = append(jobs, preflightJob{
			group: preflightGroupStagingRegistries,
			name:  "Hugging Face Credentials",
			fn: func(ctx context.Context) PreflightResult {
				return checkHuggingFaceCredentials(ctx, smVerify, pc.HuggingFaceSecretARN, hfTokenEnv, os.Getenv(hfTokenEnv), true)
			},
		})
	}
	if len(pc.ImagesToBuild) > 0 {
		jobs = append(jobs, preflightJob{
			group: preflightGroupStagingRegistries,
			name:  "Auth Sidecar",
			fn: func(context.Context) PreflightResult {
				return checkLvxAuth(pc.ImagesToBuild)
			},
		})
		jobs = append(jobs, preflightJob{
			group: preflightGroupStagingRegistries,
			name:  "ECR Pull-Through Cache",
			fn: func(ctx context.Context) PreflightResult {
				return checkECRPullThroughCache(ctx, deps.ecrc, smVerify, pc.ProjectID, dockerHubSecret, true)
			},
		})
	}
	if needsDockerHubCredentialCheck(pc) {
		jobs = append(jobs, preflightJob{
			group: preflightGroupStagingRegistries,
			name:  "ECR Runtime Cache Retention",
			fn: func(ctx context.Context) PreflightResult {
				const label = "ECR Runtime Cache Retention"
				if !cloudbootstrap.BootstrapTemplateIsCurrent(pc.Binding) {
					return failWithFix(label, fmt.Errorf("bootstrap permissions need updating"), "Run `lvx project bootstrap` and retry preflight")
				}
				prefix := defaults.RuntimePullThroughCacheRulePrefix(pc.ProjectID)
				if err := pullthrough.CheckBootstrapTemplate(ctx, deps.ecrc, deps.accountID, prefix, pc.ProjectID); err != nil {
					return fail(label, err)
				}
				pending, err := pullthrough.InspectRepositories(ctx, deps.ecrc, deps.accountID, pc.Region, pc.ProjectID)
				if err != nil {
					return fail(label, err)
				}
				if len(pending) > 0 {
					return ok(label, "policy setup is pending on deploy")
				}
				return ok(label, "project cache lifecycle policies are in place")
			},
		})
	}
	if (pc.NeedsModelStaging || len(pc.ImagesToBuild) > 0) && pc.StagingSubnetID != "" {
		jobs = append(jobs, preflightJob{
			group: preflightGroupNetworkReadiness,
			name:  "Staging Subnet Internet",
			fn: func(ctx context.Context) PreflightResult {
				return checkStagingSubnetInternetRoute(ctx, deps.ec2c, pc.StagingSubnetID)
			},
		})
	}
	return jobs
}

// accountIDFromIdentity returns the STS account ID or empty when missing.
func accountIDFromIdentity(out *sts.GetCallerIdentityOutput) string {
	if out == nil || out.Account == nil || out.Arn == nil {
		return ""
	}
	return aws.ToString(out.Account)
}
