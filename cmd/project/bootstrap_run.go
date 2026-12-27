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

package project

import (
	"context"
	"errors"
	"time"

	"lvx-deploy/internal/clioutput"
	"lvx-deploy/internal/clioutput/styles"
	"lvx-deploy/internal/cloudbootstrap"
	"lvx-deploy/internal/command"
	"lvx-deploy/internal/flags"
	projectpkg "lvx-deploy/internal/project"
	"lvx-deploy/internal/repository"
	plantypes "lvx-deploy/internal/types/plan"

	"github.com/spf13/cobra"
)

func runBootstrap(cmd *cobra.Command, opts *bootstrapOptions) error {
	presenter := clioutput.FromContext(cmd.Context())

	if cmd.Flags().Changed(flags.AWSProfile) {
		if err := persistPlanAWSProfile(cmd.Context(), opts.awsProfile); err != nil {
			return err
		}
	}

	ctx, cancel := context.WithTimeout(cmd.Context(), opts.timeout)
	defer cancel()

	session := clioutput.SessionFromContext(cmd.Context())
	sty := clioutput.ConsoleFromContext(cmd.Context()).Styles()

	repo := repository.FromContext(cmd.Context())
	_, planProj, err := command.ReadProjects(cmd.Context())
	if err != nil {
		return err
	}

	if err := projectpkg.GuardPlanMutation(planProj); err != nil {
		return err
	}

	bootCtx := cloudbootstrap.SessionFailureContextFromRepo(repo, "Cloud Bootstrap")
	cloudbootstrap.WriteBootstrapCommandHeader(session, sty, bootCtx)

	runner := cloudbootstrap.NewRunner(repo)
	runner.Progress = cloudbootstrap.NewProgressFromSession(session)
	runner.OperatorRolesOverride = opts.operatorRoles
	result, err := runner.Run(ctx)
	if err != nil {
		if renderErr := renderBootstrapFailure(presenter, sty, err); renderErr == nil {
			return clioutput.Displayed(err)
		}
		return err
	}

	return cloudbootstrap.WriteStreamFooter(presenter, cloudbootstrap.FormatBootstrapSuccessResult(sty, result))
}

func renderBootstrapFailure(presenter clioutput.Presenter, sty *styles.Styles, err error) error {
	switch {
	case errors.Is(err, cloudbootstrap.ErrRootCredentials):
		msg := clioutput.DefaultMessageRegistry.Get(clioutput.ErrorBootstrapRootCredentials)
		_ = presenter.Message(msg)
		return clioutput.Displayed(err)
	case errors.Is(err, cloudbootstrap.ErrAccountMismatch):
		msg := clioutput.DefaultMessageRegistry.Get(clioutput.ErrorBootstrapAccountMismatch, err.Error())
		_ = presenter.Message(msg)
		return clioutput.Displayed(err)
	case errors.Is(err, cloudbootstrap.ErrBootstrapPrivileges):
		msg := clioutput.DefaultMessageRegistry.Get(clioutput.ErrorBootstrapPrivileges, err.Error())
		_ = presenter.Message(msg)
		return clioutput.Displayed(err)
	case errors.Is(err, cloudbootstrap.ErrAutomationRoleAssume):
		msg := clioutput.DefaultMessageRegistry.Get(clioutput.ErrorBootstrapAutomationRoleAssume, err.Error())
		_ = presenter.Message(msg)
		return clioutput.Displayed(err)
	case errors.Is(err, cloudbootstrap.ErrInvalidBootstrapPrincipal):
		fix := "Set shared team IAM roles with --operator-role (repeatable) or provider.aws.operator_roles in lvx-plan.yaml\n" +
			"(IAM role ARNs, not assumed-role session ARNs)."
		_ = cloudbootstrap.WriteStreamFooter(presenter, cloudbootstrap.FormatBootstrapOperatorRoleFailure(sty, err, fix))
		return clioutput.Displayed(err)
	case cloudbootstrap.IsCredentialResolutionError(err):
		repo := repository.New()
		failCtx := cloudbootstrap.SessionFailureContextFromRepo(repo, "Bootstrap")
		_ = cloudbootstrap.WriteStreamFooter(presenter, cloudbootstrap.FormatBootstrapCredentialFailure(sty, failCtx, err))
		return clioutput.Displayed(err)
	default:
		return err
	}
}

func persistPlanAWSProfile(ctx context.Context, profile string) error {
	repo := repository.FromContext(ctx)
	planProj, err := repo.ReadPlan()
	if err != nil {
		return err
	}
	if planProj.Provider.AWS == nil {
		planProj.Provider.AWS = &plantypes.ProviderAWS{}
	}
	planProj.Provider.AWS.Profile = profile
	now := time.Now().UTC()
	planProj.Meta.UpdatedAt = &now
	return repo.WritePlan(planProj)
}
