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

	"lvx-deploy/internal/assets"
	"lvx-deploy/internal/clioutput"
	"lvx-deploy/internal/planentry"
	projectpkg "lvx-deploy/internal/project"
	"lvx-deploy/internal/repository"
	"lvx-deploy/internal/types/common"
)

func (cs *CommandSet[T, A, E]) preRunRotate(ctx context.Context, opts *BaseRotateOptions) error {
	errMsgs := []string{}
	if opts.Ref == "" {
		errMsgs = append(errMsgs, clioutput.DefaultMessageRegistry.Get(clioutput.ErrIDRequired).Details)
	}
	return clioutput.DisplayValidationErrors(ctx, errMsgs)
}

func (cs *CommandSet[T, A, E]) executeRotate(ctx context.Context, opts *BaseRotateOptions) error {
	repo := repository.FromContext(ctx)
	statePrj, planPrj, err := repo.ReadBothProjects()
	if err != nil {
		return err
	}
	if err := projectpkg.GuardPlanMutation(planPrj); err != nil {
		return err
	}
	projectPlan, err := repository.MergeProjects(planPrj, statePrj)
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

	rotator, ok := cs.handler.(RotatorProvider[T])
	if !ok {
		return fmt.Errorf("rotate is not supported for %s", cs.handler.ComponentKind())
	}
	if err := rotator.Rotator().ValidateCanRotate(projectPlan, *component); err != nil {
		return err
	}
	adapter := cs.handler.PlanAdapter()
	id, name := adapter.ID(*component), adapter.Name(*component)
	beforeEntry := planentry.ToPlanEntry(cs.handler.ComponentKind(), component)
	if err := adapter.SetIntent(&projectPlan, id, common.ActionRotate); err != nil {
		return fmt.Errorf("failed to mark key %s (%s) for rotation: %w", name, id, err)
	}

	presenter := clioutput.ConsoleFromContext(ctx)

	if err := SavePlan(ctx, repository.PlanFromRuntime(projectPlan)); err != nil {
		return err
	}

	msg := clioutput.DefaultMessageRegistry.Get(clioutput.OKKeyRotated, assets.ComponentLabel(id, name))
	afterEntry := planentry.ToPlanEntry(cs.handler.ComponentKind(), planentry.FindComponentByKindAndID(projectPlan, cs.handler.ComponentKind(), id))
	clioutput.PresentPlanMutationOutcome(presenter, clioutput.PlanMutationOutcome{
		Success: msg,
		Before:  beforeEntry,
		After:   afterEntry,
		Messages: []clioutput.Message{
			clioutput.DefaultMessageRegistry.Get(clioutput.InfoKeyRotateImmediateSwap),
		},
		NextSteps: true,
	})

	return nil
}
