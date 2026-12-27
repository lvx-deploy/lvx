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

package key

import (
	"lvx-deploy/internal/command"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
)

// PlanAdapter keeps key selection and plan mutations typed.
func (h *Handler) PlanAdapter() command.TypedPlanAdapter[types.Key] {
	return command.TypedPlanAdapter[types.Key]{
		RequiresDeploy: command.KeyEditRequiresDeploy,
		Kind:           "key",
		Collection:     func(project *types.Project) *[]types.Key { return &project.Keys },
		ID:             func(item types.Key) string { return item.ID },
		Name:           func(item types.Key) string { return item.Plan.Name },
		Action:         func(item types.Key) common.Action { return item.OnDeploy },
		SetAction:      func(item *types.Key, action common.Action) { item.OnDeploy = action },
		Deployed: func(project *types.Project, id string) bool {
			for _, item := range project.Keys {
				if item.ID == id && item.State.Status != "" {
					return true
				}
			}
			return false
		},
	}
}
