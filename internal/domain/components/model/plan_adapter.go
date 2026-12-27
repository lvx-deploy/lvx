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

package model

import (
	"lvx-deploy/internal/command"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/plan"
)

// PlanAdapter keeps model selection and plan mutations typed.
func (h *Handler) PlanAdapter() command.TypedPlanAdapter[plan.Model] {
	return command.TypedPlanAdapter[plan.Model]{
		RequiresDeploy: command.ModelEditRequiresDeploy,
		Kind:           "model",
		Collection:     func(project *types.Project) *[]plan.Model { return &project.Assets.Models },
		ID:             func(item plan.Model) string { return item.ID },
		Name:           func(item plan.Model) string { return item.Name },
		Action:         func(item plan.Model) common.Action { return item.OnDeploy },
		SetAction:      func(item *plan.Model, action common.Action) { item.OnDeploy = action },
		Deployed: func(project *types.Project, id string) bool {
			for _, item := range project.Assets.StateModels {
				if item.ID == id {
					return true
				}
			}
			return false
		},
		Resolve: command.ResolveModelPlanRef,
	}
}
