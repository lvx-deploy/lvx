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
	"context"
	"fmt"

	"lvx-deploy/internal/clioutput"
	"lvx-deploy/internal/command"
	"lvx-deploy/internal/flags"
	networkpkg "lvx-deploy/internal/network"
	"lvx-deploy/internal/planpreview"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/validation"

	"github.com/spf13/cobra"
)

func edgeCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "edge",
		Short: "Manage network edge (load balancer) configuration",
	}
	cmd.AddCommand(edgeAddCmd())
	cmd.AddCommand(edgeEditCmd())
	cmd.AddCommand(edgeDeleteCmd())
	cmd.AddCommand(edgeRestoreCmd())
	cmd.AddCommand(edgeWafCmd())
	return cmd
}

func edgeDeleteCmd() *cobra.Command {
	var yes bool
	cmd := &cobra.Command{
		Use:          "delete",
		Short:        "Remove network edge to stop ALB billing while keeping the VPC",
		SilenceUsage: true,
		RunE: func(cmd *cobra.Command, _ []string) error {
			ctx := cmd.Context()
			stateProj, planProj, err := command.ReadProjectsForMutation(ctx)
			if err != nil {
				return err
			}
			if !networkpkg.Exists(planProj) {
				command.PrintMessage(ctx, clioutput.InfoNetworkNotConfigured)
				return nil
			}

			presenter := clioutput.ConsoleFromContext(ctx)
			if !networkpkg.EdgeDisableNeeded(planProj, stateProj) {
				command.PrintMessage(ctx, clioutput.InfoNetworkEdgeAlreadyRemoved)
				return nil
			}
			confirmed, showDeleteWarning := confirmEdgeDisable(presenter, yes, stateProj)
			if !confirmed {
				return nil
			}

			beforeEntry := planpreview.NetworkEntry(planProj.Network)
			planProj, result := networkpkg.SetEdgeEnabled(planProj, stateProj, false)
			switch result.Outcome {
			case networkpkg.SetEdgeEnabledBlockedActiveServices:
				_ = presenter.Message(clioutput.DefaultMessageRegistry.Get(clioutput.ErrorNetworkEdgeDeleteBlocked, result.BlockCount))
				return nil
			case networkpkg.SetEdgeEnabledAlreadyRemoved:
				command.PrintMessage(ctx, clioutput.InfoNetworkEdgeAlreadyRemoved)
				return nil
			case networkpkg.SetEdgeEnabledUpdated:
				if err := command.WritePlan(ctx, planProj); err != nil {
					return err
				}
				var followUp []clioutput.Message
				if showDeleteWarning {
					if msg := edgeDeleteWarningMessage(stateProj); msg.Details != "" {
						followUp = append(followUp, msg)
					}
				}
				finishNetworkPlanChangeWithFollowUp(
					presenter,
					clioutput.OKNetworkEdited,
					beforeEntry,
					planpreview.NetworkEntry(planProj.Network),
					followUp,
				)
			}
			return nil
		},
	}
	cmd.Flags().BoolVarP(&yes, flags.Yes, flags.YesShort, false, flags.YesDesc)
	return cmd
}

func edgeRestoreCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:          "restore",
		Short:        "Restore network edge planned for deletion",
		SilenceUsage: true,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if err := command.RunRestoreFromDelete(cmd.Context(), command.RestoreFromDeleteSpec{
				SuccessCode:    clioutput.OKNetworkRestored,
				ComponentLabel: "network edge",
				Precheck:       restoreNetworkEdgePrecheck,
				Before: func(planProj plan.Project) any {
					return planpreview.NetworkEntry(planProj.Network)
				},
				After: func(planProj plan.Project) any {
					return planpreview.NetworkEntry(planProj.Network)
				},
				Restore: networkpkg.RestoreEdge,
			}); err != nil {
				return err
			}
			return nil
		},
	}
	return cmd
}

func edgeAddCmd() *cobra.Command {
	var natMode string

	cmd := &cobra.Command{
		Use:          "add",
		Short:        "Add network edge (provision load balancer on deploy)",
		SilenceUsage: true,
		PreRunE: func(cmd *cobra.Command, _ []string) error {
			if cmd.Flags().Changed(flags.NetworkEdgeEgressNATMode) {
				return validation.NetworkEdgeEgressNATMode(natMode)
			}
			return nil
		},
		RunE: func(cmd *cobra.Command, _ []string) error {
			ctx := cmd.Context()
			stateProj, planProj, err := command.ReadProjectsForMutation(ctx)
			if err != nil {
				return err
			}
			if !networkpkg.Exists(planProj) {
				command.PrintMessage(ctx, clioutput.InfoNetworkNotConfigured)
				return nil
			}

			presenter := clioutput.ConsoleFromContext(ctx)
			var parsedMode *common.NATMode
			if cmd.Flags().Changed(flags.NetworkEdgeEgressNATMode) {
				parsed, err := common.ParseNATMode(natMode)
				if err != nil {
					command.PrintMessage(ctx, clioutput.InfoGeneric, err.Error())
					return nil
				}
				parsedMode = &parsed
			}

			beforeEntry := planpreview.NetworkEntry(planProj.Network)
			planProj, result, natChange := networkpkg.EdgeAdd(planProj, stateProj, parsedMode)
			if natChange != nil && parsedMode != nil {
				printNATModeChange(presenter, *natChange, *parsedMode)
			}

			switch result.Outcome {
			case networkpkg.SetEdgeEnabledBlockedActiveServices:
				_ = presenter.Message(clioutput.DefaultMessageRegistry.Get(clioutput.ErrorNetworkEdgeDeleteBlocked, result.BlockCount))
				return nil
			case networkpkg.SetEdgeEnabledAlreadyAdded:
				if result.FoundationChanged || planProj.Network.Edge.OnDeploy == common.ActionUpdate {
					if err := command.WritePlan(ctx, planProj); err != nil {
						return err
					}
					finishNetworkPlanChange(presenter, clioutput.OKNetworkEdited, beforeEntry, planpreview.NetworkEntry(planProj.Network))
					return nil
				}
				command.PrintMessage(ctx, clioutput.InfoNetworkEdgeAlreadyAdded)
				return nil
			case networkpkg.SetEdgeEnabledUpdated:
				if result.EdgeActivateWarning {
					_ = presenter.Message(clioutput.DefaultMessageRegistry.Get(clioutput.WarnNetworkEdgeActivate))
				}
				if err := command.WritePlan(ctx, planProj); err != nil {
					return err
				}
				finishNetworkPlanChange(presenter, clioutput.OKNetworkEdited, beforeEntry, planpreview.NetworkEntry(planProj.Network))
			}
			return nil
		},
	}

	cmd.Flags().StringVar(&natMode, flags.NetworkEdgeEgressNATMode, "", flags.NetworkEdgeEgressNATModeDesc)
	return cmd
}

func edgeEditCmd() *cobra.Command {
	var natMode string

	cmd := &cobra.Command{
		Use:          "edit",
		Short:        "Edit network edge settings",
		SilenceUsage: true,
		PreRunE: func(cmd *cobra.Command, _ []string) error {
			if !cmd.Flags().Changed(flags.NetworkEdgeEgressNATMode) {
				return clioutput.DisplayValidationErrors(cmd.Context(), []string{
					fmt.Sprintf("must provide --%s (single or per_az)", flags.NetworkEdgeEgressNATMode),
				})
			}
			if err := validation.NetworkEdgeEgressNATMode(natMode); err != nil {
				return clioutput.DisplayValidationErrors(cmd.Context(), []string{err.Error()})
			}
			return nil
		},
		RunE: func(cmd *cobra.Command, _ []string) error {
			ctx := cmd.Context()
			stateProj, planProj, err := command.ReadProjectsForMutation(ctx)
			if err != nil {
				return err
			}
			if !networkpkg.Exists(planProj) {
				command.PrintMessage(ctx, clioutput.InfoNetworkNotConfigured)
				return nil
			}

			parsed, err := common.ParseNATMode(natMode)
			if err != nil {
				command.PrintMessage(ctx, clioutput.InfoGeneric, err.Error())
				return nil
			}

			presenter := clioutput.ConsoleFromContext(ctx)
			beforeEntry := planpreview.NetworkEntry(planProj.Network)
			change := networkpkg.ApplyEdgeNATMode(&planProj.Network, stateProj, parsed)
			printNATModeChange(presenter, change, parsed)
			if !change.Changed {
				return nil
			}
			if err := command.WritePlan(ctx, planProj); err != nil {
				return err
			}
			finishNetworkPlanChange(presenter, clioutput.OKNetworkEdited, beforeEntry, planpreview.NetworkEntry(planProj.Network))
			return nil
		},
	}

	cmd.Flags().StringVar(&natMode, flags.NetworkEdgeEgressNATMode, "", flags.NetworkEdgeEgressNATModeDesc)
	return cmd
}

func restoreNetworkEdgePrecheck(ctx context.Context, planProj plan.Project) bool {
	if networkpkg.Exists(planProj) {
		return true
	}
	command.PrintMessage(ctx, clioutput.InfoNetworkNotConfigured)
	return false
}
