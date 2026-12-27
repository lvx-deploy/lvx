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
	"strings"

	"lvx-deploy/internal/assets"
	"lvx-deploy/internal/clioutput"
	"lvx-deploy/internal/planentry"
	projectpkg "lvx-deploy/internal/project"
	"lvx-deploy/internal/repository"
	"lvx-deploy/internal/types/common"
)

func (cs *CommandSet[T, A, E]) preRunRestore(ctx context.Context, opts *BaseRestoreOptions) error {
	errMsgs := []string{}
	if opts.Ref == "" {
		errMsgs = append(errMsgs, clioutput.DefaultMessageRegistry.Get(clioutput.ErrIDRequired).Details)
	}
	return clioutput.DisplayValidationErrors(ctx, errMsgs)
}

func (cs *CommandSet[T, A, E]) executeRestore(ctx context.Context, opts *BaseRestoreOptions) error {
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

	component, err := cs.findComponentInPlan(projectPlan, opts.Ref)
	if err != nil {
		return err
	}
	if component == nil {
		return fmt.Errorf("%s with ID, name, or prefix %q not found", cs.handler.ComponentKind(), opts.Ref)
	}

	componentID, componentName, err := cs.componentIdentity(component)
	if err != nil {
		return err
	}
	presenter := clioutput.ConsoleFromContext(ctx)

	intent, err := cs.componentIntent(component)
	if err != nil {
		return err
	}
	if intent != common.ActionDelete {
		kind := strings.ToLower(string(cs.handler.ComponentKind()))
		msg := clioutput.DefaultMessageRegistry.Get(clioutput.InfoComponentNotPlannedDelete, kind)
		_ = presenter.Message(msg)
		return nil
	}

	if err := validateComponentRestore(projectPlan, cs.handler.ComponentKind(), componentID); err != nil {
		return err
	}

	beforeEntry := planentry.ToPlanEntry(cs.handler.ComponentKind(), component)

	restored, err := cs.handler.PlanAdapter().Restore(&projectPlan, componentID)
	if err != nil {
		return err
	}
	if !restored {
		return fmt.Errorf("failed to restore %s %s (%s)", cs.handler.ComponentKind(), componentName, componentID)
	}

	if err := SavePlan(ctx, repository.PlanFromRuntime(projectPlan)); err != nil {
		return err
	}

	componentKind := strings.ToUpper(string(cs.handler.ComponentKind()))
	messageCode := "OK_" + componentKind + "_RESTORED"
	label := assets.ComponentLabel(componentID, componentName)
	msg := clioutput.DefaultMessageRegistry.Get(messageCode, label)
	afterEntry := planentry.ToPlanEntry(cs.handler.ComponentKind(), planentry.FindComponentByKindAndID(projectPlan, cs.handler.ComponentKind(), componentID))
	kind := strings.ToLower(string(cs.handler.ComponentKind()))
	clioutput.PresentPlanMutationOutcome(presenter, clioutput.PlanMutationOutcome{
		Success: msg,
		Before:  beforeEntry,
		After:   afterEntry,
		Messages: []clioutput.Message{
			clioutput.DefaultMessageRegistry.Get(clioutput.InfoComponentNoLongerPlannedDelete, kind),
		},
		NextSteps: true,
	})

	return nil
}
