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

	"lvx-deploy/internal/clioutput"
	"lvx-deploy/internal/types/plan"
)

// RestoreFromDeleteSpec configures RunRestoreFromDelete for network, credential, and similar restore handlers.
type RestoreFromDeleteSpec struct {
	SuccessCode    string
	ComponentLabel string
	Precheck       func(ctx context.Context, planProj plan.Project) bool
	Before         func(planProj plan.Project) any
	After          func(planProj plan.Project) any
	Restore        func(planProj plan.Project) (plan.Project, bool)
	ExtraMessages  func(planProj plan.Project) []clioutput.Message
}

// RunRestoreFromDelete loads the plan (with mutation guard), restores a component planned for deletion, writes, and presents outcome.
func RunRestoreFromDelete(ctx context.Context, spec RestoreFromDeleteSpec) error {
	planProj, err := ReadPlanForMutation(ctx)
	if err != nil {
		return err
	}
	if spec.Precheck != nil && !spec.Precheck(ctx, planProj) {
		return nil
	}

	before := spec.Before(planProj)
	planProj, restored := spec.Restore(planProj)
	if !restored {
		PrintMessage(ctx, clioutput.InfoComponentNotPlannedDelete, spec.ComponentLabel)
		return nil
	}
	if err := WritePlan(ctx, planProj); err != nil {
		return err
	}

	presenter := clioutput.ConsoleFromContext(ctx)
	messages := []clioutput.Message{
		clioutput.DefaultMessageRegistry.Get(clioutput.InfoComponentNoLongerPlannedDelete, spec.ComponentLabel),
	}
	if spec.ExtraMessages != nil {
		messages = append(messages, spec.ExtraMessages(planProj)...)
	}
	clioutput.PresentPlanMutationOutcome(presenter, clioutput.PlanMutationOutcome{
		Success:   clioutput.DefaultMessageRegistry.Get(spec.SuccessCode),
		Before:    before,
		After:     spec.After(planProj),
		Messages:  messages,
		NextSteps: true,
	})
	return nil
}
