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
	"fmt"

	"lvx-deploy/internal/clioutput"
	"lvx-deploy/internal/command"
	credentialspkg "lvx-deploy/internal/credentials"
	"lvx-deploy/internal/flags"
	"lvx-deploy/internal/planpreview"
	"lvx-deploy/internal/types/plan"

	"github.com/spf13/cobra"
)

func editCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "edit",
		Short: "Edit a credential in the project plan",
	}
	cmd.AddCommand(editDockerHubCmd())
	return cmd
}

func editDockerHubCmd() *cobra.Command {
	var username string

	cmd := &cobra.Command{
		Use:          "dockerhub",
		Short:        "Edit Docker Hub credentials in the project plan",
		SilenceUsage: true,
		PreRunE: func(_ *cobra.Command, _ []string) error {
			if username == "" {
				return fmt.Errorf("--%s is required", flags.Username)
			}
			return nil
		},
		RunE: func(cmd *cobra.Command, _ []string) error {
			ctx := cmd.Context()
			planProj, err := command.ReadPlanForMutation(ctx)
			if err != nil {
				return err
			}

			beforeEntry := planpreview.CredentialsEntry(planProj.Credentials)
			planProj, result := credentialspkg.EditDockerHub(planProj, username)
			switch result.BlockReason {
			case credentialspkg.EditNotConfigured:
				command.PrintMessage(ctx, clioutput.InfoCredentialDockerHubAddFirst, flags.Username)
				return nil
			case credentialspkg.EditPlannedDelete:
				command.PrintMessage(ctx, clioutput.InfoCredentialDockerHubPlannedDelete)
				return nil
			}
			if !result.Changed {
				return nil
			}
			if err := command.WritePlan(ctx, planProj); err != nil {
				return err
			}

			presenter := clioutput.ConsoleFromContext(ctx)
			finishCredentialPlanChange(
				presenter,
				clioutput.OKCredentialDockerHubEdited,
				plan.EnvVarDockerHubToken,
				beforeEntry,
				planpreview.CredentialsEntry(planProj.Credentials),
			)
			return nil
		},
	}

	cmd.Flags().StringVar(&username, flags.Username, "", flags.UsernameDesc)
	_ = cmd.MarkFlagRequired(flags.Username)
	return cmd
}
