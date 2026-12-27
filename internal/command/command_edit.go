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

package command

import (
	"context"
	"fmt"

	"lvx-deploy/internal/clioutput"
	"lvx-deploy/internal/flags"
	"lvx-deploy/internal/planentry"
	projectpkg "lvx-deploy/internal/project"
	"lvx-deploy/internal/repository"
	"lvx-deploy/internal/types/common"

	"github.com/spf13/cobra"
)

func (cs *CommandSet[T, A, E]) registerEditFlags(cmd *cobra.Command, opts E) {
	cs.handler.RegisterEditFlags(cmd, opts)
	bindEditYesFlag(cmd, opts)
}

func bindEditYesFlag(cmd *cobra.Command, opts EditOptions) {
	cmd.Flags().BoolVarP(opts.YesFlag(), flags.Yes, flags.YesShort, false, flags.YesDesc)
}

func (cs *CommandSet[T, A, E]) preRunEdit(ctx context.Context, opts E) error {
	errMsgs, err := cs.validateEditFlags(ctx, opts)
	if err != nil {
		return err
	}
	return clioutput.DisplayValidationErrors(ctx, errMsgs)
}

func (cs *CommandSet[T, A, E]) validateEditFlags(ctx context.Context, opts E) ([]string, error) {
	validator := cs.handler.FlagValidator()
	if pav, ok := validator.(PlanAwareFlagValidator[A, E]); ok {
		projectPlan, err := cs.loadMergedProjectPlan(ctx)
		if err != nil {
			return nil, err
		}
		return pav.ValidateEditFlagsWithPlan(ctx, opts, projectPlan), nil
	}
	return validator.ValidateEditFlags(ctx, opts), nil
}

func (cs *CommandSet[T, A, E]) executeEdit(ctx context.Context, opts E) error {
	ctx = withPlanMutateResolveContext(ctx, opts)

	repo := repository.FromContext(ctx)
	statePrj, planProj, err := repo.ReadBothProjects()
	if err != nil {
		return err
	}
	if err := projectpkg.GuardPlanMutation(planProj); err != nil {
		return err
	}
	projectPlan, err := repository.MergeProjects(planProj, statePrj)
	if err != nil {
		return err
	}

	ref := opts.ComponentRef()

	component, err := cs.findComponentInPlan(projectPlan, ref)
	if err != nil {
		return err
	}
	if component == nil {
		return fmt.Errorf("%s with ID, name, or prefix %q not found", cs.handler.ComponentKind(), ref)
	}

	beforeEntry := planentry.ToPlanEntry(cs.handler.ComponentKind(), component)

	updatedComponent, err := cs.handler.Updater().Update(ctx, component, opts)
	if err != nil {
		return fmt.Errorf("failed to update %s: %w", cs.handler.ComponentKind(), err)
	}

	componentID, newName, err := cs.componentIdentity(updatedComponent)
	if err != nil {
		return err
	}

	if err := cs.handler.Updater().Validate(projectPlan, updatedComponent, componentID); err != nil {
		return err
	}

	presenter := clioutput.ConsoleFromContext(ctx)
	if confirmProvider, ok := cs.handler.(EditConfirmProvider[T, E]); ok {
		prompts := confirmProvider.EditConfirmPrompts(&projectPlan, *updatedComponent, opts)
		if dialog, ok := clioutput.MergeConfirmDialogs(prompts, ""); ok {
			if opts.SkipConfirm() {
				if err := strictConfirmSkipError(dialog); err != nil {
					return err
				}
			} else if !presenter.ConfirmWithDialog(dialog) {
				_ = clioutput.PresentOperationCancelled(presenter)
				return nil
			}
		}
	}

	adapter := cs.handler.PlanAdapter()
	requiresDeploy := adapter.RequiresDeploy == nil || adapter.RequiresDeploy(*component, *updatedComponent)
	if err := cs.handler.PlanAdapter().Update(&projectPlan, updatedComponent, requiresDeploy); err != nil {
		return err
	}

	if err := SavePlan(ctx, repository.PlanFromRuntime(projectPlan)); err != nil {
		return err
	}

	componentKind := cs.handler.ComponentKind()

	displayName := componentID
	if newName != "" {
		displayName = fmt.Sprintf("%s (%s)", newName, componentID)
	}

	var msg clioutput.Message
	switch componentKind {
	case common.ComponentKindModel:
		msg = clioutput.DefaultMessageRegistry.Get(clioutput.OKModelEdited, displayName)
	case common.ComponentKindImage:
		msg = clioutput.DefaultMessageRegistry.Get(clioutput.OKImageEdited, displayName)
	case common.ComponentKindService:
		msg = clioutput.DefaultMessageRegistry.Get(clioutput.OKServiceEdited, displayName)
	case common.ComponentKindEndpoint:
		msg = clioutput.DefaultMessageRegistry.Get(clioutput.OKEndpointEdited, displayName)
	case common.ComponentKindKey:
		msg = clioutput.DefaultMessageRegistry.Get(clioutput.OKKeyEdited, displayName)
	default:
		msg = clioutput.DefaultMessageRegistry.Get(clioutput.OKServiceEdited, displayName)
	}
	diffOpts := []clioutput.PlanEntryDiffOption{
		clioutput.WithServiceIDLabel(planentry.ServiceIDLabelFunc(projectPlan.Services)),
	}
	clioutput.PresentSuccessPlanEntryChange(presenter, msg, beforeEntry, planentry.ToPlanEntry(cs.handler.ComponentKind(), updatedComponent), diffOpts...)

	if postMsgProvider, ok := cs.handler.(EditPostMessageProvider[T, E]); ok {
		msgs := postMsgProvider.EditPostMessages(&projectPlan, *updatedComponent, opts)
		if len(msgs) > 0 {
			for _, msg := range msgs {
				_ = presenter.Message(msg)
			}
		}
	}

	clioutput.PresentPlanNextSteps(presenter)

	return nil
}
