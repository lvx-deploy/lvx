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

package network

import (
	"lvx-deploy/internal/clioutput"
	"lvx-deploy/internal/command"
	"lvx-deploy/internal/flags"
	networkpkg "lvx-deploy/internal/network"
	"lvx-deploy/internal/planpreview"

	"github.com/spf13/cobra"
)

func deleteCmd() *cobra.Command {
	var yes bool

	cmd := &cobra.Command{
		Use:          "delete",
		Short:        "Remove network foundation from the project plan",
		SilenceUsage: true,
		RunE: func(cmd *cobra.Command, _ []string) error {
			ctx := cmd.Context()
			stateProj, planProj, err := command.ReadProjectsForMutation(ctx)
			if err != nil {
				return err
			}

			presenter := clioutput.ConsoleFromContext(ctx)
			switch {
			case !networkpkg.Exists(planProj):
				command.PrintMessage(ctx, clioutput.InfoNetworkNotConfiguredInPlan)
				return nil
			case networkpkg.Deployed(stateProj):
				if !command.ConfirmOrCancel(presenter, yes, "Are you sure you want to delete the network foundation? This removes the VPC and related resources on deploy.") {
					return nil
				}
			}

			beforeFoundation := planProj.Network.Foundation
			beforeFoundation.OnDeploy = ""
			beforeEntry := planpreview.NetworkFoundationSnippet(beforeFoundation)
			planProj, result := networkpkg.Delete(planProj, stateProj)
			switch result.Outcome {
			case networkpkg.DeleteOutcomeNotConfigured:
				command.PrintMessage(ctx, clioutput.InfoNetworkNotConfiguredInPlan)
				return nil
			case networkpkg.DeleteOutcomeAlreadyPlanned:
				command.PrintMessage(ctx, clioutput.InfoNetworkAlreadyPlannedDelete)
				return nil
			case networkpkg.DeleteOutcomeBlockedActiveServices:
				_ = presenter.Message(clioutput.DefaultMessageRegistry.Get(clioutput.ErrorNetworkDeleteBlocked, result.BlockCount))
				return nil
			}

			if err := command.WritePlan(ctx, planProj); err != nil {
				return err
			}

			afterEntry := planpreview.NetworkFoundationSnippet(planProj.Network.Foundation)
			switch result.Outcome {
			case networkpkg.DeleteOutcomePlannedDelete:
				followUp := []clioutput.Message{
					clioutput.DefaultMessageRegistry.Get(clioutput.InfoNetworkDeleteDeployHint),
				}
				if result.StagingWorkersActive {
					followUp = append(followUp, clioutput.DefaultMessageRegistry.Get(clioutput.InfoNetworkDeleteStagingWorkersHint))
				}
				finishNetworkPlanChangeWithFollowUp(presenter, clioutput.OKNetworkDeleted, beforeEntry, afterEntry, followUp)
			case networkpkg.DeleteOutcomeRemovedFromPlan:
				finishNetworkPlanChange(presenter, clioutput.OKNetworkRemoved, beforeEntry, afterEntry)
			}
			return nil
		},
	}

	cmd.Flags().BoolVarP(&yes, flags.Yes, flags.YesShort, false, flags.YesDesc)
	return cmd
}
