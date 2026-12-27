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
	"errors"
	"fmt"
	"time"

	"lvx-deploy/internal/clioutput"
	"lvx-deploy/internal/project"
	"lvx-deploy/internal/repository"
	"lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

// ReadProjects preserves repository failures for the command's error boundary.
func ReadProjects(ctx context.Context) (state.Project, plan.Project, error) {
	observed, desired, err := repository.FromContext(ctx).ReadBothProjects()
	if err != nil {
		return state.Project{}, plan.Project{}, fmt.Errorf("reading project: %w", err)
	}
	return observed, desired, nil
}

func ReadProjectsForMutation(ctx context.Context) (state.Project, plan.Project, error) {
	observed, desired, err := ReadProjects(ctx)
	if err != nil {
		return state.Project{}, plan.Project{}, err
	}
	if err := project.GuardPlanMutation(desired); err != nil {
		return state.Project{}, plan.Project{}, err
	}
	return observed, desired, nil
}

func ReadPlanForMutation(ctx context.Context) (plan.Project, error) {
	_, desired, err := ReadProjectsForMutation(ctx)
	return desired, err
}

// ReadPlanIfExists distinguishes initial creation from a malformed/unreadable plan.
func ReadPlanIfExists(ctx context.Context) (plan.Project, bool, error) {
	desired, err := repository.FromContext(ctx).ReadPlan()
	if errors.Is(err, repository.ErrPlanNotFound) {
		return plan.Project{}, false, nil
	}
	if err != nil {
		return plan.Project{}, false, fmt.Errorf("reading plan: %w", err)
	}
	return desired, true, nil
}

// SavePlan persists an already prepared plan without changing its metadata.
func SavePlan(ctx context.Context, desired plan.Project) error {
	if err := repository.FromContext(ctx).WritePlan(desired); err != nil {
		return fmt.Errorf("saving plan: %w", err)
	}
	return nil
}

// WritePlan timestamps plan edits made by the network/credential workflows.
func WritePlan(ctx context.Context, desired plan.Project) error {
	now := time.Now().UTC()
	desired.Meta.UpdatedAt = &now
	return SavePlan(ctx, desired)
}

func ConfirmOrCancel(presenter *clioutput.ConsolePresenter, yes bool, prompt string) bool {
	if yes || presenter.Confirm(prompt) {
		return true
	}
	_ = clioutput.PresentOperationCancelled(presenter)
	return false
}

func PrintMessage(ctx context.Context, code string, args ...any) {
	presenter := clioutput.FromContext(ctx)
	_ = presenter.Message(clioutput.DefaultMessageRegistry.Get(code, args...))
}
