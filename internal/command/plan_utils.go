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
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
)

// findComponentInPlan finds a component by ID, name, or unique prefix in the project plan.
// Returns nil, nil if not found.
func (cs *CommandSet[T, A, E]) findComponentInPlan(project types.Project, ref string) (*T, error) {
	return cs.handler.PlanAdapter().Find(&project, ref)
}

func editOnDeployAfterEdit(deployed bool, existing common.Action, requiresDeploy bool) common.Action {
	if !requiresDeploy {
		return existing
	}
	if deployed {
		return common.ActionUpdate
	}
	if common.HasOnDeploy(existing) {
		return existing
	}
	return ""
}

// removeAt preserves the input slice while removing the selected element.
func removeAt[T any](items []T, index int) []T {
	result := make([]T, 0, len(items)-1)
	result = append(result, items[:index]...)
	return append(result, items[index+1:]...)
}
