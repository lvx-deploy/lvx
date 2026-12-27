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
	"time"

	"lvx-deploy/internal/repository"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/version"
)

// IdentityResolver resolves AWS caller identity for bootstrap.
type IdentityResolver func(ctx context.Context, profile, region string) (AWSIdentity, string, error)

// Result is the outcome of a bootstrap run.
type Result struct {
	ProjectName               string
	ProjectID                 string
	Provider                  common.Provider
	Profile                   string
	Region                    string
	CredSource                string
	AccountID                 string
	CallerARN                 string
	OperatorRoleARNs          []string
	AutomationRoleARN         string
	SessionRoleARN            string
	SessionInstanceProfileARN string
	BootstrapStackName        string
	AutomationRoleAssumedARN  string
	Outcome                   Outcome
	StackUpdated              bool
	StateWritten              bool
	StateCreated              bool
	StateProviderBefore       any
	StateProviderAfter        any
}

// Runner binds a local project to a cloud account and provisions bootstrap IAM.
type Runner struct {
	Repo                  repository.Repository
	ResolveIdentity       IdentityResolver
	ResolvePrincipal      BootstrapPrincipalResolver
	OperatorRolesOverride []string
	DeployStack           StackDeployer
	VerifyAssume          AssumeAutomationRoleVerifier
	Progress              ProgressReporter
}

// NewRunner returns a Runner with default AWS integrations.
func NewRunner(repo repository.Repository) *Runner {
	r := &Runner{
		Repo:            repo,
		ResolveIdentity: ResolveAWSIdentity,
		DeployStack:     NewCFNStackDeployer(),
		VerifyAssume:    DefaultAssumeAutomationRoleVerifier,
	}
	r.ResolvePrincipal = r.defaultResolvePrincipal
	return r
}

func (r *Runner) defaultResolvePrincipal(ctx context.Context, profile, region string, identity AWSIdentity, explicit []string) ([]string, error) {
	cfg, err := loadBootstrapAWSConfig(ctx, profile, region)
	if err != nil {
		return nil, err
	}
	return ResolveOperatorRoleARNs(ctx, cfg, identity.CallerARN, explicit)
}

// Run loads the project, binds the AWS account, deploys bootstrap IAM, and verifies deploy-role assumption.
func (r *Runner) Run(ctx context.Context) (Result, error) {
	if r.Repo == nil {
		return Result{}, fmt.Errorf("bootstrap runner has no repository")
	}
	if r.ResolveIdentity == nil {
		return Result{}, fmt.Errorf("bootstrap runner has no identity resolver")
	}
	if r.DeployStack == nil {
		return Result{}, fmt.Errorf("bootstrap runner has no stack deployer")
	}
	if r.VerifyAssume == nil {
		return Result{}, fmt.Errorf("bootstrap runner has no deploy-role verifier")
	}
	if r.ResolvePrincipal == nil {
		return Result{}, fmt.Errorf("bootstrap runner has no principal resolver")
	}

	stateProj, plan, err := repository.ReadBothProjectsForAWS(r.Repo)
	if err != nil {
		return Result{}, err
	}
	if err := ValidateBootstrapPlan(plan); err != nil {
		return Result{}, err
	}

	profile := repository.ResolveAWSProfile(plan)
	region := repository.AWSRegionFromPlan(plan)

	progress := progressReporterOrNoop(r.Progress)

	identity, credSource, err := r.ResolveIdentity(ctx, profile, region)
	if err != nil {
		return Result{}, err
	}

	progress.Begin(plan.Name, plan.ID, region, identity.AccountID)
	progress.Section("Account access")
	progress.StepRunning("Resolve AWS credentials")
	progress.StepSuccess("Resolve AWS credentials")

	progress.StepRunning("Bind AWS account")
	updated, outcome, accountChanged, err := ApplyAWSBinding(plan, stateProj, identity)
	if err != nil {
		return Result{}, err
	}
	progress.StepSuccess("Bind AWS account")

	explicitRoles := NormalizeOperatorRoleARNs(r.OperatorRolesOverride)
	if len(explicitRoles) == 0 {
		explicitRoles = repository.AWSOperatorRolesFromPlan(plan)
	}

	progress.StepRunning("Resolve operator role")
	operatorRoleARNs, err := r.ResolvePrincipal(ctx, profile, region, identity, explicitRoles)
	if err != nil {
		return Result{}, err
	}
	progress.StepSuccess("Resolve operator role")

	progress.Section("Provisioning bootstrap IAM")
	stackOutputs, err := r.DeployStack.EnsureBootstrapStack(ctx, StackDeployRequest{
		ProjectID:        plan.ID,
		AccountID:        identity.AccountID,
		Region:           region,
		Profile:          profile,
		OperatorRoleARNs: operatorRoleARNs,
		Progress:         progress,
	})
	if err != nil {
		return Result{}, err
	}

	updated, bootstrapChanged := ApplyBootstrapMetadata(updated, stackOutputs, operatorRoleARNs)
	changed := accountChanged || bootstrapChanged

	progress.StepRunning("Verify automation role assumption")
	assumedIdentity, err := r.VerifyAssume(ctx, profile, region, stackOutputs.AutomationRoleARN)
	if err != nil {
		return Result{}, err
	}
	progress.StepSuccess("Verify automation role assumption")
	if assumedIdentity.AccountID != identity.AccountID {
		return Result{}, fmt.Errorf("%w: automation role resolved account %s, expected %s",
			ErrAutomationRoleAssume, assumedIdentity.AccountID, identity.AccountID)
	}
	if !strings.Contains(assumedIdentity.CallerARN, AutomationRoleName(plan.ID)) {
		return Result{}, fmt.Errorf("%w: assumed identity %q is not the automation role", ErrAutomationRoleAssume, assumedIdentity.CallerARN)
	}

	if !AutomationSessionRolesDistinct(stackOutputs.AutomationRoleARN, stackOutputs.SessionRoleARN) {
		return Result{}, fmt.Errorf("bootstrap stack returned identical deploy and runtime roles")
	}

	var (
		stateWritten        bool
		stateCreated        bool
		stateProviderBefore any
		stateProviderAfter  any
	)
	if changed {
		stateWritten = true
		stateCreated = !r.Repo.StateExists()
		if !stateCreated {
			if prior, err := r.Repo.ReadState(); err == nil {
				stateProviderBefore = BootstrapStateProviderSnippet(prior.Provider.AWS)
			}
		}
		stateProviderAfter = BootstrapStateProviderSnippet(updated.Provider.AWS)

		progress.StepRunning("Write bootstrap state")
		now := time.Now().UTC()
		if updated.Meta.CreatedAt.IsZero() {
			updated.Meta.CreatedAt = plan.Meta.CreatedAt
		}
		updated.Meta.UpdatedAt = &now
		updated.Meta.CLIVer = version.CurrentCLIVer
		if err := r.Repo.WriteState(updated); err != nil {
			return Result{}, fmt.Errorf("writing state file: %w", err)
		}
		progress.StepSuccess("Write bootstrap state")
	}

	return Result{
		ProjectName:               plan.Name,
		ProjectID:                 plan.ID,
		Provider:                  common.ProviderAWS,
		Profile:                   profile,
		Region:                    region,
		CredSource:                credSource,
		AccountID:                 identity.AccountID,
		CallerARN:                 identity.CallerARN,
		OperatorRoleARNs:          operatorRoleARNs,
		AutomationRoleARN:         stackOutputs.AutomationRoleARN,
		SessionRoleARN:            stackOutputs.SessionRoleARN,
		SessionInstanceProfileARN: stackOutputs.SessionInstanceProfileARN,
		BootstrapStackName:        stackOutputs.StackName,
		AutomationRoleAssumedARN:  assumedIdentity.CallerARN,
		Outcome:                   outcome,
		StackUpdated:              bootstrapChanged || accountChanged,
		StateWritten:              stateWritten,
		StateCreated:              stateCreated,
		StateProviderBefore:       stateProviderBefore,
		StateProviderAfter:        stateProviderAfter,
	}, nil
}
