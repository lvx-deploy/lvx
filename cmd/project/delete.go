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
	"fmt"

	"lvx-deploy/internal/clioutput"
	"lvx-deploy/internal/command"
	"lvx-deploy/internal/flags"
	projectpkg "lvx-deploy/internal/project"
	flight "lvx-deploy/internal/projectstatus"
	"lvx-deploy/internal/repository"
	"lvx-deploy/internal/types/common"

	"github.com/spf13/cobra"
)

func DeleteCmd() *cobra.Command {
	var yes, cascade bool

	cmd := &cobra.Command{
		Use:          "delete",
		Short:        "Plan the project for deletion",
		Long:         "Plan the project for deletion in lvx-plan.yaml. Deploy removes project-scoped resources (storage bucket, worker IAM, security groups) once all other deployed components are gone. Planned components not yet deployed (on_deploy: CREATE/UPDATE with no cloud state) are removed from the plan. Use --cascade to plan all deployed components for deletion in one step.",
		SilenceUsage: true,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runProjectDelete(cmd.Context(), yes, cascade)
		},
	}

	cmd.Flags().BoolVarP(&yes, flags.Yes, flags.YesShort, false, flags.YesDesc)
	cmd.Flags().BoolVar(&cascade, flags.Cascade, false, "Also plan all deployed components for deletion")
	return cmd
}

func RestoreCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:          "restore",
		Short:        "Restore a project planned for deletion",
		SilenceUsage: true,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runProjectRestore(cmd.Context())
		},
	}
	return cmd
}

func init() {
	Cmd.AddCommand(DeleteCmd())
	Cmd.AddCommand(RestoreCmd())
}

func runProjectDelete(ctx context.Context, yes, cascade bool) error {
	statePrj, planProj, err := command.ReadProjects(ctx)
	if err != nil {
		return err
	}

	if planProj.OnDeploy == common.ActionDelete {
		presenter := clioutput.FromContext(ctx)
		_ = presenter.Message(clioutput.DefaultMessageRegistry.Get(clioutput.InfoProjectAlreadyPlannedDelete))
		return nil
	}

	merged, err := repository.MergeProjects(planProj, statePrj)
	if err != nil {
		return err
	}

	presenter := clioutput.ConsoleFromContext(ctx)
	blockers := projectpkg.LiveComponents(merged)
	pendingOnly := projectpkg.PendingOnlyComponents(merged)

	if cascade {
		if inflight := flight.DeleteBlockers(merged, statePrj); len(inflight) > 0 {
			msg := clioutput.FormatInFlightBlockedMessage(inflight, "plan project for cascade deletion")
			_ = presenter.Block(clioutput.StatusLine(presenter.Styles(), clioutput.CheckboxFail, msg))
			return clioutput.Displayed(fmt.Errorf("cannot cascade delete project: work still in progress"))
		}
		if len(blockers) > 0 || len(pendingOnly) > 0 {
			_ = presenter.Block(projectpkg.FormatCascadePreview(blockers, pendingOnly, planProj.Name, planProj.ID, presenter.Styles()))
		}
		confirmPrompt := projectpkg.FormatCascadeConfirmPrompt(planProj.Name, planProj.ID, len(blockers), pendingOnly)
		if !yes && !presenter.Confirm(confirmPrompt) {
			_ = clioutput.PresentOperationCancelled(presenter)
			return nil
		}

		planned := projectpkg.PlanCascadeDeletes(&merged)
		planProj = repository.PlanFromRuntime(merged)

		if err := command.SavePlan(ctx, planProj); err != nil {
			return err
		}

		projectpkg.PresentProjectDeletePlanOutcome(presenter, planned, &merged)
		return nil
	}

	ok, blockers := projectpkg.CanPlanForDeletion(merged)
	if !ok {
		_ = presenter.Block(projectpkg.FormatDeleteBlockedMessage(planProj.Name, planProj.ID, blockers, presenter.Styles()))
		return clioutput.Displayed(fmt.Errorf("cannot delete project: deployed components remain"))
	}

	_ = presenter.Block(projectpkg.FormatShellDeletePreview(pendingOnly, presenter.Styles()))

	confirmPrompt := projectpkg.FormatShellDeleteConfirmPrompt(planProj.Name, planProj.ID, pendingOnly)
	if !yes && !presenter.Confirm(confirmPrompt) {
		_ = clioutput.PresentOperationCancelled(presenter)
		return nil
	}

	planned := projectpkg.PlanShellForDeletion(&merged)
	planProj = repository.PlanFromRuntime(merged)

	if err := command.SavePlan(ctx, planProj); err != nil {
		return err
	}

	projectpkg.PresentProjectDeletePlanOutcome(presenter, planned, &merged)
	return nil
}

func runProjectRestore(ctx context.Context) error {
	_, planProj, err := command.ReadProjects(ctx)
	if err != nil {
		return err
	}

	presenter := clioutput.FromContext(ctx)
	if planProj.OnDeploy != common.ActionDelete {
		_ = presenter.Message(clioutput.DefaultMessageRegistry.Get(clioutput.InfoProjectNotPlannedDelete))
		return nil
	}

	if !projectpkg.Restore(&planProj) {
		return fmt.Errorf("failed to restore project %s (%s)", planProj.Name, planProj.ID)
	}

	if err := command.SavePlan(ctx, planProj); err != nil {
		return err
	}

	clioutput.PresentPlanMutationOutcome(presenter, clioutput.PlanMutationOutcome{
		Success: clioutput.DefaultMessageRegistry.Get(clioutput.OKProjectRestored, planProj.Name, planProj.ID),
		Messages: []clioutput.Message{
			clioutput.DefaultMessageRegistry.Get(clioutput.InfoProjectNoLongerPlannedDelete),
		},
		NextSteps: true,
	})
	return nil
}
