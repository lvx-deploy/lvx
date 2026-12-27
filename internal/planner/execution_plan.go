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

package planner

import (
	"context"
	"time"

	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
)

// PlanMode selects how the execution plan is built.
type PlanMode int

const (
	// PlanModeLocal builds from plan/state only (lvx plan).
	PlanModeLocal PlanMode = iota
	// PlanModeDeploy may enrich the plan with AWS audit results before confirm.
	PlanModeDeploy
)

const (
	NetworkFoundationComponentID       = "network-foundation"
	NetworkFoundationRepairComponentID = "network-foundation-repair"
	NetworkEdgeComponentID             = "network-edge"
	ModelStagingWorkerComponentID      = "model-staging-worker"
)

// IsSyntheticComponentID reports whether id is an internal planner key rather than
// a user-assigned component identifier (srv-*, ept-*, etc.).
func IsSyntheticComponentID(id string) bool {
	switch id {
	case NetworkFoundationComponentID,
		NetworkFoundationRepairComponentID,
		NetworkEdgeComponentID,
		ProjectStorageComponentID,
		DockerHubCredentialsComponentID,
		HuggingFaceCredentialsComponentID,
		ModelStagingWorkerComponentID,
		LvxAuthBinariesComponentID,
		AuthManifestsComponentID,
		ProjectComponentID:
		return true
	default:
		return false
	}
}

// NetworkFoundationAuditResult is the outcome of a deploy-time foundation AWS audit.
type NetworkFoundationAuditResult struct {
	RepairNeeded       bool
	PublicRoutingReady bool
}

// ExecutionPlanOptions configures BuildExecutionPlan.
type ExecutionPlanOptions struct {
	Mode                   PlanMode
	NetworkFoundationAudit func(ctx context.Context) (*NetworkFoundationAuditResult, error)
}

// ExecutionPlan is the shared operation list for plan display and deploy execution.
type ExecutionPlan struct {
	Diff        *DiffResult
	Operations  []Operation
	AWSEnriched bool
}

// BuildExecutionPlan compares plan and state and returns ordered operations.
func BuildExecutionPlan(plan, state *types.Project, opts ExecutionPlanOptions) (*ExecutionPlan, error) {
	p := NewPlanner(plan, state)
	diff := p.GetDiff()

	if opts.Mode == PlanModeDeploy && opts.NetworkFoundationAudit != nil && plan != nil && plan.Network != nil && !ProjectDeletePending(plan) {
		result, err := opts.NetworkFoundationAudit(context.Background())
		if err != nil {
			return nil, err
		}
		if result != nil {
			now := time.Now().UTC()
			types.ApplyPublicRoutingReadiness(plan.Network, result.PublicRoutingReady, now)
			if state != nil && state.Network != nil {
				types.ApplyPublicRoutingReadiness(state.Network, result.PublicRoutingReady, now)
			}
			diff.Network = applyDeployNetworkAudit(diff.Network, plan.Network, result)
		}
	}

	suppressNonDeleteWork(diff)

	ops := buildOperationOrderFromDiff(diff)
	return &ExecutionPlan{
		Diff:        diff,
		Operations:  ops,
		AWSEnriched: opts.Mode == PlanModeDeploy && opts.NetworkFoundationAudit != nil,
	}, nil
}

func applyDeployNetworkAudit(current NetworkDiff, network *types.Network, audit *NetworkFoundationAuditResult) NetworkDiff {
	if network == nil || audit == nil {
		return current
	}
	if !network.Plan.FoundationDesired() {
		return current
	}
	if network.Plan.Foundation.OnDeploy == common.ActionDelete {
		return current
	}
	if audit.RepairNeeded && current.ToCreateFoundation == nil {
		current.ToRepairFoundation = network
		current.ToCreateFoundation = nil
	} else if !audit.RepairNeeded {
		current.ToRepairFoundation = nil
	}
	return current
}

func buildOperationOrderFromDiff(diff *DiffResult) []Operation {
	if diff == nil {
		return nil
	}
	p := &Planner{plan: diff.Plan, state: diff.State, diff: diff}
	return p.buildOperationOrder()
}
