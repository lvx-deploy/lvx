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
	"lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/validation"

	"github.com/spf13/cobra"
)

func addCmd() *cobra.Command {
	var cidr string
	var zoneCount int

	cmd := &cobra.Command{
		Use:          "add",
		Short:        "Add network foundation to the project plan",
		SilenceUsage: true,
		PreRunE: func(cmd *cobra.Command, _ []string) error {
			errMsgs := []string{}
			if err := validation.VPCCIDR(plan.NetworkCIDROrDefault(cidr)); err != nil {
				errMsgs = append(errMsgs, err.Error())
			}
			zc := plan.NetworkZoneCountOrDefault(zoneCount)
			if err := validation.NetworkZoneCount(zc); err != nil {
				errMsgs = append(errMsgs, err.Error())
			}
			return clioutput.DisplayValidationErrors(cmd.Context(), errMsgs)
		},
		RunE: func(cmd *cobra.Command, _ []string) error {
			ctx := cmd.Context()
			planProj, err := command.ReadPlanForMutation(ctx)
			if err != nil {
				return err
			}

			beforeEntry := planpreview.NetworkEntry(planProj.Network)
			planProj, result := networkpkg.Add(planProj, networkpkg.AddRequest{
				CIDR:      cidr,
				ZoneCount: zoneCount,
			})

			switch result.Outcome {
			case networkpkg.AddOutcomeAlreadyConfigured:
				command.PrintMessage(ctx, clioutput.InfoNetworkAlreadyConfigured)
				return nil
			default:
				if err := command.WritePlan(ctx, planProj); err != nil {
					return err
				}
				presenter := clioutput.ConsoleFromContext(ctx)
				finishNetworkPlanChange(presenter, clioutput.OKNetworkAdded, beforeEntry, planpreview.NetworkEntry(planProj.Network), result.CIDR, result.ZoneCount)
			}
			return nil
		},
	}

	cmd.Flags().StringVar(&cidr, flags.NetworkCIDR, plan.DefaultNetworkCIDR, flags.NetworkCIDRDesc)
	cmd.Flags().IntVar(&zoneCount, flags.NetworkZoneCount, plan.DefaultNetworkZoneCount, flags.NetworkZoneCountDesc)
	return cmd
}
