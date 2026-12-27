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

package credentials

import (
	"context"

	"lvx-deploy/internal/clioutput"
	"lvx-deploy/internal/command"
	"lvx-deploy/internal/planpreview"
	"lvx-deploy/internal/types/plan"
)

func runCredentialDelete(ctx context.Context, p credentialProvider, yes bool) error {
	stateProj, planProj, err := command.ReadProjects(ctx)
	if err != nil {
		return err
	}
	if !p.configured(planProj.Credentials) && !p.deployed(stateProj) {
		command.PrintMessage(ctx, p.infoNotConfigured)
		return nil
	}
	if p.plannedDelete(planProj.Credentials) {
		command.PrintMessage(ctx, p.infoAlreadyPlannedDelete)
		return nil
	}

	presenter := clioutput.ConsoleFromContext(ctx)
	if !command.ConfirmOrCancel(presenter, yes, p.confirmPrompt) {
		return nil
	}

	beforeEntry := p.deleteEntry(planProj.Credentials)
	planProj = p.delete(planProj, stateProj)
	if err := command.WritePlan(ctx, planProj); err != nil {
		return err
	}

	finishCredentialPlanChange(presenter, p.okDeleted, "", beforeEntry, p.deleteEntry(planProj.Credentials))
	return nil
}

func runCredentialRestore(ctx context.Context, p credentialProvider) error {
	if err := command.RunRestoreFromDelete(ctx, command.RestoreFromDeleteSpec{
		SuccessCode:    p.okRestored,
		ComponentLabel: p.restoreComponentLabel,
		Precheck: func(ctx context.Context, planProj plan.Project) bool {
			if p.configured(planProj.Credentials) {
				return true
			}
			command.PrintMessage(ctx, p.infoNotConfigured)
			return false
		},
		Before: func(planProj plan.Project) any {
			return planpreview.CredentialsEntry(planProj.Credentials)
		},
		After: func(planProj plan.Project) any {
			return planpreview.CredentialsEntry(planProj.Credentials)
		},
		Restore: p.restore,
		ExtraMessages: func(_ plan.Project) []clioutput.Message {
			if msg, ok := credentialEnvHintMessage(p.tokenEnv); ok {
				return []clioutput.Message{msg}
			}
			return nil
		},
	}); err != nil {
		return err
	}
	return nil
}
