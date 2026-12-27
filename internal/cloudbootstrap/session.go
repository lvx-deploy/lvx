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

package cloudbootstrap

import (
	"context"
	"fmt"
	"strings"

	"lvx-deploy/internal/repository"
	plantypes "lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/sts"
)

const deploySessionName = "lvx-deploy"

// AWSSession is a validated, deploy-role-assumed AWS session for cloud operations.
type AWSSession struct {
	Plan                 plantypes.Project
	State                state.Project
	Profile              string
	Region               string
	CredSource           string
	Binding              BootstrapBinding
	OperatorIdentity     AWSIdentity
	OperatorPrincipalARN string
	DeployIdentity       AWSIdentity
	Config               aws.Config
}

// SessionOpener opens a cloud session from a repository.
type SessionOpener func(ctx context.Context, repo repository.Repository) (AWSSession, error)

type sessionDeps struct {
	loadConfig       func(context.Context, string, string) (aws.Config, error)
	retrieveCreds    func(context.Context, aws.Config) (string, error)
	operatorIdentity func(context.Context, aws.Config) (AWSIdentity, error)
	resolvePrincipal func(context.Context, aws.Config, AWSIdentity) (string, error)
	assumeAutomation func(context.Context, aws.Config, string, string) (aws.Config, error)
	deployIdentity   func(context.Context, aws.Config) (AWSIdentity, error)
}

var defaultSessionDeps = sessionDeps{
	loadConfig:       loadBootstrapAWSConfig,
	retrieveCreds:    retrieveCredSource,
	operatorIdentity: identityFromConfig,
	resolvePrincipal: resolveOperatorPrincipalARN,
	assumeAutomation: ConfigWithAutomationRole,
	deployIdentity:   identityFromConfig,
}

func resolveOperatorPrincipalARN(ctx context.Context, cfg aws.Config, identity AWSIdentity) (string, error) {
	return ResolveBootstrapPrincipalARN(ctx, cfg, identity.CallerARN, "")
}

// OpenAWSSession loads the project, validates bootstrap binding, verifies the operator
// account, and returns an AWS config using the project's LvxDeployAutomationRole.
func OpenAWSSession(ctx context.Context, repo repository.Repository) (AWSSession, error) {
	stateProj, plan, err := repository.ReadBothProjectsForAWS(repo)
	if err != nil {
		return AWSSession{}, err
	}
	return openAWSSessionFromProjects(ctx, plan, stateProj, defaultSessionDeps)
}

// OpenAWSSessionFromProjects validates bootstrap binding and prepares a deploy-role session.
func OpenAWSSessionFromProjects(ctx context.Context, plan plantypes.Project, stateProj state.Project) (AWSSession, error) {
	return openAWSSessionFromProjects(ctx, plan, stateProj, defaultSessionDeps)
}

func openAWSSessionFromProjects(ctx context.Context, plan plantypes.Project, stateProj state.Project, deps sessionDeps) (AWSSession, error) {
	if err := ValidateBootstrapPlan(plan); err != nil {
		return AWSSession{}, err
	}

	binding, err := EnsureBootstrapped(stateProj)
	if err != nil {
		return AWSSession{}, err
	}

	profile := repository.ResolveAWSProfile(plan)
	region := repository.AWSRegionFromPlan(plan)

	baseCfg, err := deps.loadConfig(ctx, profile, region)
	if err != nil {
		return AWSSession{}, err
	}

	credSource, err := deps.retrieveCreds(ctx, baseCfg)
	if err != nil {
		return AWSSession{}, fmt.Errorf("no AWS credentials resolved: %w", err)
	}

	operatorIdentity, err := deps.operatorIdentity(ctx, baseCfg)
	if err != nil {
		return AWSSession{}, err
	}
	if IsRootCallerARN(operatorIdentity.CallerARN) {
		return AWSSession{}, ErrRootCredentials
	}
	if err := VerifyOperatorAccount(binding, operatorIdentity.AccountID); err != nil {
		return AWSSession{}, err
	}

	operatorPrincipalARN, err := deps.resolvePrincipal(ctx, baseCfg, operatorIdentity)
	if err != nil {
		return AWSSession{}, err
	}

	deployCfg, err := deps.assumeAutomation(ctx, baseCfg, binding.AutomationRoleARN, deploySessionName)
	if err != nil {
		return AWSSession{}, FormatAutomationRoleAssumeError(err, binding.OperatorRoleARNs)
	}
	if strings.TrimSpace(deployCfg.Region) != region {
		return AWSSession{}, fmt.Errorf("internal error: deploy config region %q != project region %q", deployCfg.Region, region)
	}

	deployIdentity, err := deps.deployIdentity(ctx, deployCfg)
	if err != nil {
		return AWSSession{}, err
	}
	if deployIdentity.AccountID != binding.AccountID {
		return AWSSession{}, fmt.Errorf("%w: automation role resolved account %s, expected %s",
			ErrAutomationRoleAssume, deployIdentity.AccountID, binding.AccountID)
	}

	return AWSSession{
		Plan:                 plan,
		State:                stateProj,
		Profile:              profile,
		Region:               region,
		CredSource:           credSource,
		Binding:              binding,
		OperatorIdentity:     operatorIdentity,
		OperatorPrincipalARN: operatorPrincipalARN,
		DeployIdentity:       deployIdentity,
		Config:               deployCfg,
	}, nil
}

// PrepareDeployConfig is a convenience wrapper for provider initialization.
func PrepareDeployConfig(ctx context.Context, plan plantypes.Project, stateProj state.Project) (aws.Config, error) {
	if stubCfg, ok := e2eStubDeployConfig(plan); ok {
		return stubCfg, nil
	}
	session, err := OpenAWSSessionFromProjects(ctx, plan, stateProj)
	if err != nil {
		return aws.Config{}, err
	}
	return session.Config, nil
}

func retrieveCredSource(ctx context.Context, cfg aws.Config) (string, error) {
	creds, err := cfg.Credentials.Retrieve(ctx)
	if err != nil {
		return "", err
	}
	return creds.Source, nil
}

func identityFromConfig(ctx context.Context, cfg aws.Config) (AWSIdentity, error) {
	out, err := sts.NewFromConfig(cfg).GetCallerIdentity(ctx, &sts.GetCallerIdentityInput{})
	if err != nil {
		return AWSIdentity{}, fmt.Errorf("sts:GetCallerIdentity failed: %w", err)
	}
	identity := AWSIdentity{
		AccountID: strings.TrimSpace(aws.ToString(out.Account)),
		CallerARN: strings.TrimSpace(aws.ToString(out.Arn)),
	}
	if identity.AccountID == "" {
		return AWSIdentity{}, fmt.Errorf("sts:GetCallerIdentity returned an empty account ID")
	}
	return identity, nil
}

// ResolveAWSIdentityFromConfig resolves the current AWS caller from an already
// loaded SDK config. It is used by post-teardown tooling that cannot assume a
// project automation role after the bootstrap stack has been deleted.
func ResolveAWSIdentityFromConfig(ctx context.Context, cfg aws.Config) (AWSIdentity, error) {
	return identityFromConfig(ctx, cfg)
}
