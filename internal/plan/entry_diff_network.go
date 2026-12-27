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

	"lvx-deploy/internal/planner"
	"lvx-deploy/internal/planpreview"
	"lvx-deploy/internal/repository"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
	plantypes "lvx-deploy/internal/types/plan"
)

func entryDiffForNetwork(op planner.Operation) (before, after any, ok bool) {
	net := networkFromOperation(op)
	if net == nil {
		return nil, nil, false
	}
	full := repository.NetworkToPlanNetwork(net)

	switch op.ComponentID {
	case planner.NetworkFoundationComponentID:
		return entryDiffNetworkFoundation(op.Action, full, net)
	case planner.NetworkFoundationRepairComponentID:
		return entryDiffNetworkFoundationRepair(net, full)
	case planner.NetworkEdgeComponentID:
		return entryDiffNetworkEdge(op.Action, net, full)
	default:
		switch op.Action {
		case common.ActionDelete:
			if net != nil {
				return entryDiffNetworkFoundation(common.ActionDelete, full, net)
			}
			return full, nil, true
		case common.ActionUpdate:
			before := networkFoundationSlice(foundationPlanFromDeployedState(net))
			after := networkFoundationSlice(full.Foundation)
			before.Foundation.OnDeploy = ""
			after.Foundation.OnDeploy = ""
			return before, after, true
		default:
			return nil, nil, false
		}
	}
}

func networkFromOperation(op planner.Operation) *types.Network {
	switch v := op.Component.(type) {
	case *types.Network:
		return v
	case types.Network:
		return &v
	default:
		return nil
	}
}

func networkFoundationSlice(f plantypes.NetworkFoundation) plantypes.Network {
	return plantypes.Network{Foundation: f}
}

func networkFoundationDiffEntry(f plantypes.NetworkFoundation) any {
	return planpreview.NetworkFoundationSnippet(f)
}

func networkEdgeSlice(e plantypes.NetworkEdge) plantypes.Network {
	return plantypes.Network{Edge: plantypes.NormalizeNetworkEdge(e)}
}

func entryDiffNetworkFoundation(action common.Action, full plantypes.Network, net *types.Network) (before, after any, ok bool) {
	switch action {
	case common.ActionCreate:
		beforeEnabled := false
		beforeF := plantypes.NetworkFoundation{
			Enabled:   &beforeEnabled,
			Cidr:      full.Foundation.Cidr,
			ZoneCount: full.Foundation.ZoneCount,
		}
		// Plan Diff after side: post-deploy effective enabled. Matches plan.DefaultNetwork() + on_deploy CREATE
		// (FoundationDesired while enabled stays false in lvx-plan.yaml until deploy completes).
		afterF := foundationPlanDiffAfterCreate(full.Foundation)
		return networkFoundationDiffEntry(beforeF), networkFoundationDiffEntry(afterF), true
	case common.ActionDelete:
		if net == nil {
			return nil, nil, false
		}
		beforeF := foundationPlanFromDeployedState(net)
		beforeF.OnDeploy = ""
		return networkFoundationDiffEntry(beforeF), networkFoundationDiffEntry(foundationPlanAfterDelete(full.Foundation)), true
	default:
		return nil, nil, false
	}
}

func entryDiffNetworkFoundationRepair(net *types.Network, full plantypes.Network) (before, after any, ok bool) {
	beforeSlice := networkFoundationSlice(foundationPlanFromDeployedState(net))
	afterSlice := networkFoundationSlice(full.Foundation)
	return beforeSlice, afterSlice, true
}

func foundationPlanDiffAfterCreate(f plantypes.NetworkFoundation) plantypes.NetworkFoundation {
	out := f
	enabled := true
	out.Enabled = &enabled
	return out
}

func edgePlanDiffAfterCreate(e plantypes.NetworkEdge) plantypes.NetworkEdge {
	e.Enabled = true
	return e
}

// edgePlanDiffBeforeCreate is the Plan Diff before side for edge CREATE: same plan
// fields as after deploy except edge stays disabled (not yet provisioned).
func edgePlanDiffBeforeCreate(e plantypes.NetworkEdge) plantypes.NetworkEdge {
	out := plantypes.NormalizeNetworkEdge(e)
	out.Enabled = false
	out.OnDeploy = ""
	return out
}

func foundationPlanAfterDelete(f plantypes.NetworkFoundation) plantypes.NetworkFoundation {
	out := f
	out.OnDeploy = ""
	disabled := false
	out.Enabled = &disabled
	return out
}

func foundationPlanFromDeployedState(net *types.Network) plantypes.NetworkFoundation {
	enabled := net.Plan.Foundation.Enabled
	if types.NetworkFoundationComplete(net) {
		enabled = true
	}
	f := plantypes.NetworkFoundation{
		Cidr:      net.Plan.Foundation.CIDR,
		ZoneCount: net.Plan.Foundation.ZoneCount,
		Enabled:   &enabled,
	}
	if net.State.AWS != nil {
		awsF := net.State.AWS.Foundation
		if cidr := strings.TrimSpace(awsF.VPC.CIDR); cidr != "" {
			f.Cidr = cidr
		}
		if awsF.AZCount > 0 {
			f.ZoneCount = awsF.AZCount
		}
	}
	f.OnDeploy = ""
	return f
}

func entryDiffNetworkEdge(action common.Action, net *types.Network, full plantypes.Network) (before, after any, ok bool) {
	afterEdge := plantypes.NormalizeNetworkEdge(full.Edge)
	switch action {
	case common.ActionCreate:
		beforeEdge := edgePlanDiffBeforeCreate(full.Edge)
		// Same outcome projection as foundation CREATE when edge.enabled stays false until deploy.
		afterEdge = edgePlanDiffAfterCreate(afterEdge)
		return networkEdgeSlice(beforeEdge), networkEdgeSlice(afterEdge), true
	case common.ActionDelete:
		return networkEdgeSlice(afterEdge), networkEdgeSlice(plantypes.NormalizeNetworkEdge(plantypes.NetworkEdge{})), true
	case common.ActionUpdate:
		beforeSlice := networkEdgeSlice(edgePlanFromDeployedState(net))
		afterSlice := networkEdgeSlice(afterEdge)
		beforeSlice.Edge.OnDeploy = ""
		afterSlice.Edge.OnDeploy = ""
		return beforeSlice, afterSlice, true
	default:
		return nil, nil, false
	}
}

func edgePlanFromDeployedState(net *types.Network) plantypes.NetworkEdge {
	edge := plantypes.NormalizeNetworkEdge(plantypes.NetworkEdge{
		Enabled:  net.Plan.Edge.Enabled,
		OnDeploy: net.Plan.Edge.OnDeploy,
		WAF: plantypes.NetworkEdgeWAF{
			Enabled:             net.Plan.Edge.WAF.Enabled,
			RateLimitPerFiveMin: net.Plan.Edge.WAF.RateLimitPerFiveMin,
			ChatBodySizePolicy:  net.Plan.Edge.WAF.ChatBodySizePolicy,
		},
		Egress: plantypes.NetworkEdgeEgress{
			NAT: plantypes.NetworkEdgeEgressNAT{
				Mode: string(net.Plan.Edge.Egress.NATMode),
			},
		},
	})
	if types.NetworkEdgeComplete(net) {
		edge.Enabled = true
	}
	if net.State.AWS != nil && net.State.AWS.Edge != nil && net.State.AWS.Edge.WAF != nil &&
		strings.TrimSpace(net.State.AWS.Edge.WAF.ARN) != "" {
		edge.WAF.Enabled = true
		edge.WAF.ChatBodySizePolicy = net.State.AWS.Edge.WAF.ChatBodySizePolicy
		if edge.WAF.ChatBodySizePolicy == "strict" && net.Plan.Edge.WAF.ChatBodySizePolicy == "" {
			edge.WAF.ChatBodySizePolicy = ""
		}
		if rate := net.State.AWS.Edge.WAF.RateLimitPerFiveMin; rate > 0 {
			edge.WAF.RateLimitPerFiveMin = rate
		}
	}
	edge.OnDeploy = ""
	return edge
}
