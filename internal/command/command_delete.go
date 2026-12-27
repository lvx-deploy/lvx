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
	"lvx-deploy/internal/repository"
)

func (cs *CommandSet[T, A, E]) preRunDelete(ctx context.Context, opts *BaseDeleteOptions) error {
	errMsgs := []string{}
	if opts.Ref == "" {
		errMsgs = append(errMsgs, clioutput.DefaultMessageRegistry.Get(clioutput.ErrIDRequired).Details)
	}
	return clioutput.DisplayValidationErrors(ctx, errMsgs)
}

func (cs *CommandSet[T, A, E]) executeDelete(ctx context.Context, opts *BaseDeleteOptions) error {
	repo := repository.FromContext(ctx)
	statePrj, planProj, err := repo.ReadBothProjects()
	if err != nil {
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

	presenter := clioutput.ConsoleFromContext(ctx)
	componentID, componentName, err := cs.componentIdentity(component)
	if err != nil {
		return err
	}

	useCascade := opts.Cascade && cs.supportsCascadeDelete()
	var depTree *DependencyNode
	if useCascade {
		depTree = buildDependencyTree(projectPlan, cs.handler.ComponentKind(), componentID, componentName)
	} else {
		canDelete, reason, blockedBy := cs.handler.Deleter().Check(component, projectPlan)
		if !canDelete {
			if blockedBy > 0 {
				tree := cs.formatDeleteBlockedMessageWithTree(componentID, componentName, reason, projectPlan, presenter.Styles())
				_ = presenter.Block(tree)
				return clioutput.Displayed(fmt.Errorf("cannot delete: blocked by dependents"))
			}
			return fmt.Errorf("%s cannot be deleted: %s", cs.handler.ComponentKind(), reason)
		}
	}

	if useCascade && cascadeHasDependents(depTree) {
		_ = presenter.Block(FormatComponentCascadeDeletePreview(presenter.Styles(), depTree))
	}

	totalCount := 1
	if depTree != nil {
		totalCount = len(dependencyNodesPostOrder(depTree))
	}
	confirmPrompt := formatCascadeConfirmPrompt(cs.handler.ComponentKind(), componentName, componentID, totalCount)
	if !useCascade {
		confirmPrompt = fmt.Sprintf("Are you sure you want to delete %s %s (%s)?", cs.handler.ComponentKind(), componentName, componentID)
		if componentName == "" {
			confirmPrompt = fmt.Sprintf("Are you sure you want to delete %s with ID %s?", cs.handler.ComponentKind(), componentID)
		}
	}

	if !opts.Yes && !presenter.Confirm(confirmPrompt) {
		_ = clioutput.PresentOperationCancelled(presenter)
		return nil
	}

	componentKind := cs.handler.ComponentKind()
	beforeEntry := planentry.ToPlanEntry(componentKind, component)

	var wasRemoved bool
	var cascadePlanned []cascadePlannedComponent
	if useCascade {
		cascadePlanned, err = planCascadeDeletes(&projectPlan, depTree, cs.adapters)
		if err != nil {
			return err
		}
		if len(cascadePlanned) > 0 {
			wasRemoved = cascadePlanned[len(cascadePlanned)-1].Removed
		}
	} else {
		wasRemoved, err = cs.handler.PlanAdapter().Delete(&projectPlan, componentID)
		if err != nil {
			return err
		}
	}

	if err := SavePlan(ctx, repository.PlanFromRuntime(projectPlan)); err != nil {
		return err
	}

	if useCascade && len(cascadePlanned) > 0 {
		// Post-order planned list is leaf-first; print root-first to match the preview tree.
		for i := len(cascadePlanned) - 1; i >= 0; i-- {
			item := cascadePlanned[i]
			msg := cascadePlannedSuccessMessage(item)
			var afterEntry any
			if !item.Removed {
				afterEntry = planentry.ToPlanEntry(item.Kind, planentry.FindComponentByKindAndID(projectPlan, item.Kind, item.ID))
			}
			clioutput.PresentSuccessPlanEntryChange(presenter, msg, item.BeforeEntry, afterEntry)
		}
	} else {
		kindLabel := strings.ToUpper(string(componentKind))
		var messageCode string
		if wasRemoved {
			messageCode = "OK_" + kindLabel + "_REMOVED"
		} else {
			messageCode = "OK_" + kindLabel + "_DELETED"
		}
		label := assets.ComponentLabel(componentID, componentName)
		msg := clioutput.DefaultMessageRegistry.Get(messageCode, label)

		var afterEntry any
		if !wasRemoved {
			afterEntry = planentry.ToPlanEntry(componentKind, planentry.FindComponentByKindAndID(projectPlan, componentKind, componentID))
		}
		clioutput.PresentPlanMutationOutcome(presenter, clioutput.PlanMutationOutcome{
			Success:   msg,
			Before:    beforeEntry,
			After:     afterEntry,
			NextSteps: true,
		})
		return nil
	}

	clioutput.PresentPlanNextSteps(presenter)

	return nil
}
