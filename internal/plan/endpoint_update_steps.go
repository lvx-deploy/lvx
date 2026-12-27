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

package plan

import (
	"strings"

	"lvx-deploy/internal/httprouting"
	"lvx-deploy/internal/planner"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
)

func filterPendingEndpointSubsteps(op planner.Operation, diff *planner.DiffResult, substeps []OperationSubstep) []OperationSubstep {
	if diff == nil || op.ComponentType != common.ComponentKindEndpoint {
		return substeps
	}
	if op.Action != common.ActionUpdate && op.Action != common.ActionCreate {
		return substeps
	}

	ept, ok := op.Component.(types.Endpoint)
	if !ok {
		return substeps
	}

	serviceTargetDrift := httprouting.EndpointServiceTargetDrift(diff.Plan, diff.State, ept)
	var pending []OperationSubstep
	for _, substep := range substeps {
		if substep.Key == "" {
			pending = append(pending, substep)
			continue
		}
		switch substep.Key {
		case types.StepAWSEndpointListenerRuleRetarget:
			if !serviceTargetDrift {
				continue
			}
		case types.StepAWSEndpointListenerRuleCreate:
			if serviceTargetDrift {
				continue
			}
		}
		display := substep.Display
		if substep.Key == types.StepAWSEndpointListenerRuleRetarget && serviceTargetDrift {
			if label := endpointRetargetSubstepDisplay(diff.Plan, ept); label != "" {
				display = label
			}
		}
		pending = append(pending, OperationSubstep{Key: substep.Key, Display: display})
	}
	return pending
}

func endpointRetargetSubstepDisplay(project *types.Project, endpoint types.Endpoint) string {
	if project == nil {
		return ""
	}
	serviceID := strings.TrimSpace(endpoint.Plan.ServiceID)
	if serviceID == "" {
		return ""
	}
	for _, srv := range project.Services {
		if srv.ID == serviceID {
			name := strings.TrimSpace(srv.DisplayName())
			if name == "" {
				return ""
			}
			return "Retarget ALB listener rule to " + name
		}
	}
	return ""
}
