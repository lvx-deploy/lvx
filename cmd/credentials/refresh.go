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

package credentials

import (
	"context"

	"lvx-deploy/internal/clioutput"
	"lvx-deploy/internal/command"
	credentialspkg "lvx-deploy/internal/credentials"
	"lvx-deploy/internal/flags"
	"lvx-deploy/internal/planpreview"
	"lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"

	"github.com/spf13/cobra"
)

func refreshCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "refresh",
		Short: "Plan a token refresh for a configured credential",
		Long: `Mark Docker Hub or Hugging Face credentials so the next deploy stores the current token.

The username is unchanged. Tokens are read from environment variables at deploy time and are never stored in lvx-plan.yaml.`,
	}
	cmd.AddCommand(refreshDockerHubCmd())
	cmd.AddCommand(refreshHuggingFaceCmd())
	return cmd
}

func refreshDockerHubCmd() *cobra.Command {
	return &cobra.Command{
		Use:          "docker_hub",
		Short:        "Plan a Docker Hub token refresh",
		SilenceUsage: true,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if err := runCredentialRefresh(cmd.Context(), dockerHubRefresh); err != nil {
				return err
			}
			return nil
		},
	}
}

func refreshHuggingFaceCmd() *cobra.Command {
	return &cobra.Command{
		Use:          "huggingface",
		Short:        "Plan a Hugging Face token refresh",
		SilenceUsage: true,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if err := runCredentialRefresh(cmd.Context(), huggingFaceRefresh); err != nil {
				return err
			}
			return nil
		},
	}
}

type credentialRefresh struct {
	label             string
	tokenEnv          string
	okRefreshed       string
	notConfigured     string
	notConfiguredArgs []any
	plannedDelete     string
	refresh           func(plan.Project, state.Project) (plan.Project, credentialspkg.RefreshResult)
}

var dockerHubRefresh = credentialRefresh{
	label:             "Docker Hub",
	tokenEnv:          plan.EnvVarDockerHubToken,
	okRefreshed:       clioutput.OKCredentialDockerHubRefreshed,
	notConfigured:     clioutput.InfoCredentialDockerHubAddFirst,
	notConfiguredArgs: []any{flags.Username},
	plannedDelete:     clioutput.InfoCredentialDockerHubPlannedDelete,
	refresh:           credentialspkg.RefreshDockerHub,
}

var huggingFaceRefresh = credentialRefresh{
	label:         "Hugging Face",
	tokenEnv:      plan.EnvVarHuggingFaceToken,
	okRefreshed:   clioutput.OKCredentialHuggingFaceRefreshed,
	notConfigured: clioutput.InfoCredentialHuggingFaceNotConfigured,
	plannedDelete: clioutput.InfoCredentialHuggingFaceAlreadyPlannedDelete,
	refresh:       credentialspkg.RefreshHuggingFace,
}

func runCredentialRefresh(ctx context.Context, spec credentialRefresh) error {
	stateProj, planProj, err := command.ReadProjectsForMutation(ctx)
	if err != nil {
		return err
	}

	beforeEntry := planpreview.CredentialsEntry(planProj.Credentials)
	planProj, result := spec.refresh(planProj, stateProj)
	switch result.Outcome {
	case credentialspkg.RefreshOutcomeNotConfigured:
		command.PrintMessage(ctx, spec.notConfigured, spec.notConfiguredArgs...)
		return nil
	case credentialspkg.RefreshOutcomePlannedDelete:
		command.PrintMessage(ctx, spec.plannedDelete)
		return nil
	case credentialspkg.RefreshOutcomeAlreadyPlanned:
		command.PrintMessage(ctx, clioutput.InfoCredentialRefreshAlreadyPlanned, spec.label, spec.tokenEnv)
		printEnvHint(clioutput.ConsoleFromContext(ctx), spec.tokenEnv)
		return nil
	case credentialspkg.RefreshOutcomePendingCreate:
		command.PrintMessage(ctx, clioutput.InfoCredentialRefreshPendingCreate, spec.label, spec.tokenEnv)
		printEnvHint(clioutput.ConsoleFromContext(ctx), spec.tokenEnv)
		return nil
	}

	if err := command.WritePlan(ctx, planProj); err != nil {
		return err
	}
	finishCredentialPlanChange(
		clioutput.ConsoleFromContext(ctx),
		spec.okRefreshed,
		spec.tokenEnv,
		beforeEntry,
		planpreview.CredentialsEntry(planProj.Credentials),
	)
	return nil
}
