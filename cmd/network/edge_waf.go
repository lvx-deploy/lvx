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
	"fmt"

	"lvx-deploy/internal/clioutput"
	"lvx-deploy/internal/command"
	"lvx-deploy/internal/defaults"
	"lvx-deploy/internal/flags"
	networkpkg "lvx-deploy/internal/network"
	"lvx-deploy/internal/planpreview"
	"lvx-deploy/internal/validation"

	"github.com/spf13/cobra"
)

func edgeWafCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "waf",
		Short: "Configure AWS WAF on the project load balancer",
		Long:  "Opt in to LVX-managed AWS WAF on the network edge ALB (rate limit + AWS managed rule group).\nSee " + defaults.DocsURL + "/03-guides/aws-waf-edge/",
	}
	cmd.AddCommand(edgeWafEnableCmd())
	cmd.AddCommand(edgeWafDisableCmd())
	return cmd
}

func edgeWafEnableCmd() *cobra.Command {
	rateLimit := defaults.DefaultEdgeWAFRateLimitPerFiveMin
	var policy string
	cmd := &cobra.Command{
		Use:          "enable",
		Short:        "Enable LVX-managed WAF on the project ALB",
		SilenceUsage: true,
		PreRunE: func(cmd *cobra.Command, _ []string) error {
			if cmd.Flags().Changed(flags.NetworkEdgeWAFChatBodyPolicy) && policy != "strict" && policy != "count" {
				return fmt.Errorf("--chat-body-size-policy must be strict or count")
			}
			if cmd.Flags().Changed(flags.NetworkEdgeWAFRateLimit) {
				return validation.EdgeWAFRateLimitPerFiveMin(rateLimit)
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
			beforeEntry := planpreview.NetworkEntry(planProj.Network)
			if cmd.Flags().Changed(flags.NetworkEdgeWAFChatBodyPolicy) && !cmd.Flags().Changed(flags.NetworkEdgeWAFRateLimit) {
				rateLimit = planProj.Network.Edge.WAF.RateLimitPerFiveMin
			}
			updated, result, err := networkpkg.SetEdgeWAFEnable(planProj, stateProj, rateLimit, policy)
			if err != nil {
				command.PrintMessage(ctx, clioutput.InfoGeneric, err.Error())
				return nil
			}
			if result.Outcome == networkpkg.SetEdgeWAFUnchanged {
				command.PrintMessage(ctx, clioutput.InfoGeneric, "network edge WAF is already enabled with those settings")
				return nil
			}
			if err := command.WritePlan(ctx, updated); err != nil {
				return err
			}
			finishNetworkPlanChange(presenter, clioutput.OKNetworkEdited, beforeEntry, planpreview.NetworkEntry(updated.Network))
			return nil
		},
	}
	cmd.Flags().StringVar(&policy, flags.NetworkEdgeWAFChatBodyPolicy, "", "Chat request body size policy: strict or count")
	cmd.Flags().IntVar(&rateLimit, flags.NetworkEdgeWAFRateLimit, defaults.DefaultEdgeWAFRateLimitPerFiveMin, flags.NetworkEdgeWAFRateLimitDesc)
	return cmd
}

func edgeWafDisableCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:          "disable",
		Short:        "Disable LVX-managed WAF on the project ALB",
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
			beforeEntry := planpreview.NetworkEntry(planProj.Network)
			updated, result := networkpkg.SetEdgeWAFDisable(planProj, stateProj)
			if result.Outcome == networkpkg.SetEdgeWAFUnchanged {
				command.PrintMessage(ctx, clioutput.InfoGeneric, "network edge WAF is not enabled in the plan")
				return nil
			}
			if err := command.WritePlan(ctx, updated); err != nil {
				return err
			}
			finishNetworkPlanChange(presenter, clioutput.OKNetworkEdited, beforeEntry, planpreview.NetworkEntry(updated.Network))
			return nil
		},
	}
	return cmd
}
