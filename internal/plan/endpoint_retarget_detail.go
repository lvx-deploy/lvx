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
	"fmt"
	"strings"

	"lvx-deploy/internal/httprouting"
	"lvx-deploy/internal/planner"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
)

func endpointServiceRetargetDetail(diff *planner.DiffResult, op planner.Operation) string {
	if diff == nil || op.ComponentType != common.ComponentKindEndpoint {
		return ""
	}
	ept, ok := op.Component.(types.Endpoint)
	if !ok {
		return ""
	}
	if !httprouting.EndpointServiceTargetDrift(diff.Plan, diff.State, ept) {
		return ""
	}
	toLabel := servicePlanLabel(diff.Plan, ept.Plan.ServiceID)
	fromLabel := serviceLabelForTargetGroup(diff.State, httprouting.EndpointPersistedTargetGroupARN(findStateEndpoint(diff.State, ept.ID)))
	if fromLabel == "" {
		fromLabel = "previous service"
	}
	if toLabel == "" {
		toLabel = ept.Plan.ServiceID
	}
	return fmt.Sprintf("service: %s -> %s", fromLabel, toLabel)
}

func findStateEndpoint(project *types.Project, id string) types.Endpoint {
	if project == nil {
		return types.Endpoint{}
	}
	for _, ept := range project.Endpoints {
		if ept.ID == id {
			return ept
		}
	}
	return types.Endpoint{}
}

func servicePlanLabel(project *types.Project, serviceID string) string {
	if project == nil || serviceID == "" {
		return ""
	}
	for _, srv := range project.Services {
		if srv.ID != serviceID {
			continue
		}
		return formatServiceRef(srv.DisplayName(), srv.ID)
	}
	return serviceID
}

func serviceLabelForTargetGroup(project *types.Project, tgARN string) string {
	tgARN = strings.TrimSpace(tgARN)
	if project == nil || tgARN == "" {
		return ""
	}
	for _, srv := range project.Services {
		if httprouting.ServiceTargetGroupARN(srv) == tgARN {
			return formatServiceRef(srv.DisplayName(), srv.ID)
		}
	}
	return ""
}

func formatServiceRef(name, id string) string {
	name = strings.TrimSpace(name)
	if name == "" {
		return id
	}
	if id == "" {
		return name
	}
	return fmt.Sprintf("%s (%s)", name, id)
}
