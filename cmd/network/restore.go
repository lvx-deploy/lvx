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

	"lvx-deploy/internal/clioutput"
	"lvx-deploy/internal/command"
	networkpkg "lvx-deploy/internal/network"
	"lvx-deploy/internal/planpreview"
	"lvx-deploy/internal/types/plan"

	"github.com/spf13/cobra"
)

func restoreCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:          "restore",
		Short:        "Restore network foundation planned for deletion",
		SilenceUsage: true,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if err := command.RunRestoreFromDelete(cmd.Context(), command.RestoreFromDeleteSpec{
				SuccessCode:    clioutput.OKNetworkRestored,
				ComponentLabel: "network foundation",
				Precheck:       restoreNetworkFoundationPrecheck,
				Before: func(planProj plan.Project) any {
					return planpreview.NetworkEntry(planProj.Network)
				},
				After: func(planProj plan.Project) any {
					return planpreview.NetworkEntry(planProj.Network)
				},
				Restore: networkpkg.Restore,
			}); err != nil {
				return err
			}
			return nil
		},
	}
	return cmd
}

func restoreNetworkFoundationPrecheck(ctx context.Context, planProj plan.Project) bool {
	if networkpkg.Exists(planProj) {
		return true
	}
	command.PrintMessage(ctx, clioutput.InfoNetworkNotConfiguredInPlan)
	return false
}
