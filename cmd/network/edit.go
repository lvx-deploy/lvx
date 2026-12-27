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
	"lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/validation"

	"github.com/spf13/cobra"
)

type editOpts struct {
	yes       bool
	cidr      *string
	zoneCount *int
}

func editCmd() *cobra.Command {
	opts := &editOpts{}
	var tempCIDR string
	var tempZoneCount int

	cmd := &cobra.Command{
		Use:          "edit",
		Short:        "Edit network foundation in the project plan",
		SilenceUsage: true,
		PreRunE: func(cmd *cobra.Command, _ []string) error {
			if cmd.Flags().Changed(flags.NetworkCIDR) {
				opts.cidr = &tempCIDR
			}
			if cmd.Flags().Changed(flags.NetworkZoneCount) {
				opts.zoneCount = &tempZoneCount
			}
			return editPreRun(cmd, opts)
		},
		RunE: func(cmd *cobra.Command, _ []string) error {
			if err := editRun(cmd.Context(), opts); err != nil {
				return err
			}
			return nil
		},
	}

	cmd.Flags().BoolVarP(&opts.yes, flags.Yes, flags.YesShort, false, flags.YesDesc)
	cmd.Flags().StringVar(&tempCIDR, flags.NetworkCIDR, "", flags.NetworkCIDRDesc)
	cmd.Flags().IntVar(&tempZoneCount, flags.NetworkZoneCount, 0, flags.NetworkZoneCountDesc)
	return cmd
}

func editPreRun(cmd *cobra.Command, opts *editOpts) error {
	errMsgs := []string{}
	if opts.cidr == nil && opts.zoneCount == nil {
		errMsgs = append(errMsgs, fmt.Sprintf(
			"must provide at least one field to update (--%s or --%s)",
			flags.NetworkCIDR,
			flags.NetworkZoneCount,
		))
	}
	if opts.cidr != nil {
		if err := validation.VPCCIDR(*opts.cidr); err != nil {
			errMsgs = append(errMsgs, err.Error())
		}
	}
	if opts.zoneCount != nil {
		if err := validation.NetworkZoneCount(*opts.zoneCount); err != nil {
			errMsgs = append(errMsgs, err.Error())
		}
	}
	return clioutput.DisplayValidationErrors(cmd.Context(), errMsgs)
}

func editRun(ctx context.Context, opts *editOpts) error {
	stateProj, planProj, err := command.ReadProjectsForMutation(ctx)
	if err != nil {
		return err
	}

	req := networkpkg.EditRequest{
		CIDR:      opts.cidr,
		ZoneCount: opts.zoneCount,
	}

	presenter := clioutput.ConsoleFromContext(ctx)
	if opts.zoneCount != nil && networkpkg.Deployed(stateProj) {
		newCount := plan.NetworkZoneCountOrDefault(*opts.zoneCount)
		deployedCount := networkpkg.DeployedFoundationZoneCount(stateProj.Network)
		if newCount > deployedCount {
			if !confirmZoneCountExpand(presenter, opts.yes, deployedCount, newCount) {
				return nil
			}
		}
	}

	beforeEntry := planpreview.NetworkEntry(planProj.Network)
	planProj, result := networkpkg.Edit(planProj, stateProj, req)

	switch result.BlockReason {
	case networkpkg.EditNotConfigured:
		command.PrintMessage(ctx, clioutput.InfoNetworkNotConfigured)
		return nil
	case networkpkg.EditImmutableCIDR:
		_ = presenter.Message(clioutput.DefaultMessageRegistry.Get(clioutput.ErrorNetworkImmutableCIDR))
		return nil
	case networkpkg.EditZoneCountDecrease:
		_ = presenter.Message(clioutput.DefaultMessageRegistry.Get(clioutput.ErrorNetworkZoneCountDecrease))
		return nil
	case networkpkg.EditZoneCountNotIncreased:
		_ = presenter.Message(clioutput.DefaultMessageRegistry.Get(clioutput.ErrorNetworkZoneCountNotIncreased))
		return nil
	case networkpkg.EditEdgeBlockedActiveServices:
		_ = presenter.Message(clioutput.DefaultMessageRegistry.Get(clioutput.ErrorNetworkEdgeDeleteBlocked, result.BlockCount))
		return nil
	case networkpkg.EditEdgeAlreadyRemoved:
		command.PrintMessage(ctx, clioutput.InfoNetworkEdgeAlreadyRemoved)
		return nil
	}

	if !result.Changed {
		return nil
	}
	if err := command.WritePlan(ctx, planProj); err != nil {
		return err
	}
	var followUp []clioutput.Message
	if result.ZoneCountEdgeUpdate {
		followUp = append(followUp, clioutput.DefaultMessageRegistry.Get(clioutput.InfoNetworkZoneCountEdgeDeployHint))
	}
	finishNetworkPlanChangeWithFollowUp(presenter, clioutput.OKNetworkEdited, beforeEntry, planpreview.NetworkEntry(planProj.Network), followUp)
	return nil
}
