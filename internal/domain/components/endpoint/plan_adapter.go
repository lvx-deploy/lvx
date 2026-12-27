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

package endpoint

import (
	"lvx-deploy/internal/command"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
)

// PlanAdapter keeps endpoint selection and plan mutations typed.
func (h *Handler) PlanAdapter() command.TypedPlanAdapter[types.Endpoint] {
	return command.TypedPlanAdapter[types.Endpoint]{
		RequiresDeploy: command.EndpointEditRequiresDeploy,
		Kind:           "endpoint",
		Collection:     func(project *types.Project) *[]types.Endpoint { return &project.Endpoints },
		ID:             func(item types.Endpoint) string { return item.ID },
		Name:           func(item types.Endpoint) string { return item.Plan.Name },
		Action:         func(item types.Endpoint) common.Action { return item.OnDeploy },
		SetAction:      func(item *types.Endpoint, action common.Action) { item.OnDeploy = action },
		Deployed: func(project *types.Project, id string) bool {
			for _, item := range project.Endpoints {
				if item.ID == id && item.State.Status != "" {
					return true
				}
			}
			return false
		},
	}
}
