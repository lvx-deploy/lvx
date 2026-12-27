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

package deploycommand

import (
	"context"
	"fmt"

	"lvx-deploy/internal/deploy"
	"lvx-deploy/internal/instance"
	"lvx-deploy/internal/repository"
	plantypes "lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

func persistInstanceReconcile(
	ctx context.Context,
	repo repository.Repository,
	orchestrator *deploy.Orchestrator,
	planProj *plantypes.Project,
	stateProj *state.Project,
) (instance.ReconcileReport, error) {
	report, err := instance.ReconcileDefaults(ctx, planProj, stateProj)
	if err != nil {
		return report, err
	}
	if !report.Changed {
		return report, nil
	}
	if err := repo.WritePlan(*planProj); err != nil {
		return report, fmt.Errorf("failed to write plan after instance-type reconcile: %w", err)
	}
	if err := refreshProjectAfterInstanceReconcile(orchestrator, *planProj); err != nil {
		return report, err
	}
	return report, nil
}

func refreshProjectAfterInstanceReconcile(orchestrator *deploy.Orchestrator, planProj plantypes.Project) error {
	if orchestrator == nil {
		return nil
	}
	return orchestrator.RefreshMergedProject(planProj)
}
