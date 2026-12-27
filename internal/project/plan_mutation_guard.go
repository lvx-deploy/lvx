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
	"errors"

	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
	plantypes "lvx-deploy/internal/types/plan"
)

// ErrPlanMutationWhileDeletePending blocks plan changes while the project root is planned for deletion.
var ErrPlanMutationWhileDeletePending = errors.New("project is planned for deletion; run `lvx project restore` before adding or changing components")

// GuardPlanMutation returns ErrPlanMutationWhileDeletePending when plan marks the project for deletion.
func GuardPlanMutation(plan plantypes.Project) error {
	return guardPlanMutationOnDeploy(plan.OnDeploy)
}

// GuardPlanMutationRuntime is GuardPlanMutation for a merged runtime project.
func GuardPlanMutationRuntime(project types.Project) error {
	return guardPlanMutationOnDeploy(project.OnDeploy)
}

func guardPlanMutationOnDeploy(onDeploy common.Action) error {
	if onDeploy == common.ActionDelete {
		return ErrPlanMutationWhileDeletePending
	}
	return nil
}
