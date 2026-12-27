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

func (cs *CommandSet[T, A, E]) registerAddFlags(cmd *cobra.Command, opts A) {
	cs.handler.RegisterAddFlags(cmd, opts)
	bindAddYesFlag(cmd, opts)
}

func bindAddYesFlag(cmd *cobra.Command, opts AddOptions) {
	cmd.Flags().BoolVarP(opts.YesFlag(), flags.Yes, flags.YesShort, false, flags.YesDesc)
}

func (cs *CommandSet[T, A, E]) preRunAdd(ctx context.Context, opts A) error {
	errMsgs, err := cs.validateAddFlags(ctx, opts)
	if err != nil {
		return err
	}
	return clioutput.DisplayValidationErrors(ctx, errMsgs)
}

func (cs *CommandSet[T, A, E]) validateAddFlags(ctx context.Context, opts A) ([]string, error) {
	validator := cs.handler.FlagValidator()
	if pav, ok := validator.(PlanAwareFlagValidator[A, E]); ok {
		projectPlan, err := cs.loadMergedProjectPlan(ctx)
		if err != nil {
			return nil, err
		}
		return pav.ValidateAddFlagsWithPlan(ctx, opts, projectPlan), nil
	}
	return validator.ValidateAddFlags(ctx, opts), nil
}

func (cs *CommandSet[T, A, E]) executeAdd(ctx context.Context, opts A) error {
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

	newComponent, err := cs.handler.Adder().Create(ctx, opts, &projectPlan)
	if err != nil {
		return fmt.Errorf("failed to create %s: %w", cs.handler.ComponentKind(), err)
	}

	presenter := clioutput.ConsoleFromContext(ctx)
	if dupProvider, ok := cs.handler.(DuplicateAddConfirmProvider[T]); ok {
		if prompt, found := dupProvider.DuplicateAddPrompt(&projectPlan, newComponent); found {
			if !opts.SkipConfirm() && !presenter.Confirm(prompt) {
				_ = clioutput.PresentOperationCancelled(presenter)
				return nil
			}
		}
	}

	if confirmProvider, ok := cs.handler.(AddConfirmProvider[T, A]); ok {
		prompts := confirmProvider.AddConfirmPrompts(&projectPlan, newComponent, opts)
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

	// Validate using domain-layer validation
	if err := cs.handler.Adder().Validate(projectPlan, newComponent); err != nil {
		return err
	}

	var companions []AddCompanion
	if companionProvider, ok := cs.handler.(AddCompanionProvider[T, A]); ok {
		var err error
		companions, err = companionProvider.AddCompanions(&projectPlan, newComponent, opts)
		if err != nil {
			return err
		}
	}
	if companionValidator, ok := cs.handler.(AddCompanionValidator); ok {
		for _, companion := range companions {
			if err := companionValidator.ValidateAddCompanion(projectPlan, companion); err != nil {
				return err
			}
		}
	}

	cs.handler.PlanAdapter().Add(&projectPlan, newComponent)

	for _, companion := range companions {
		if cs.addKey == nil {
			return fmt.Errorf("no plan adapter for key companion")
		}
		cs.addKey(&projectPlan, companion.Key)
	}

	if err := SavePlan(ctx, repository.PlanFromRuntime(projectPlan)); err != nil {
		return err
	}

	writeAddComponentOutput := func(kind common.ComponentKind, component any) {
		planEntry := planentry.ToPlanEntryForAdd(kind, component)
		if planEntry != nil {
			clioutput.PresentSuccessPlanEntryChange(presenter, addSuccessMessage(kind), nil, planEntry)
			return
		}
		_ = presenter.Message(addSuccessMessage(kind))
	}

	writeAddComponentOutput(cs.handler.ComponentKind(), newComponent)

	for _, companion := range companions {
		writeAddComponentOutput(common.ComponentKindKey, companion.Key)
	}

	if postMsgProvider, ok := cs.handler.(AddPostMessageProvider[T, A]); ok {
		msgs := postMsgProvider.AddPostMessages(ctx, &projectPlan, newComponent, opts)
		if len(msgs) > 0 {
			for _, msg := range msgs {
				_ = presenter.Message(msg)
			}
		}
	}

	clioutput.PresentPlanNextSteps(presenter)

	return nil
}

func addSuccessMessage(kind common.ComponentKind) clioutput.Message {
	switch kind {
	case common.ComponentKindModel:
		return clioutput.DefaultMessageRegistry.Get(clioutput.OKModelAdded)
	case common.ComponentKindImage:
		return clioutput.DefaultMessageRegistry.Get(clioutput.OKImageAdded)
	case common.ComponentKindService:
		return clioutput.DefaultMessageRegistry.Get(clioutput.OKServiceAdded)
	case common.ComponentKindEndpoint:
		return clioutput.DefaultMessageRegistry.Get(clioutput.OKEndpointAdded)
	case common.ComponentKindKey:
		return clioutput.DefaultMessageRegistry.Get(clioutput.OKKeyAdded)
	default:
		return clioutput.DefaultMessageRegistry.Get(clioutput.OKServiceAdded)
	}
}
