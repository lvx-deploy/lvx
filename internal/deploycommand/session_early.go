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

	"lvx-deploy/internal/defaults"
	"lvx-deploy/internal/deploy"
	"lvx-deploy/internal/deploy/inflight"
	"lvx-deploy/internal/planner"
)

// classifyDeploySessionLocal builds a local execution plan (no AWS audit) and classifies the session.
func classifyDeploySessionLocal(o *deploy.Orchestrator) (*planner.ExecutionPlan, inflight.Report, deploySession, error) {
	if o == nil {
		return nil, inflight.Report{}, deploySession{}, fmt.Errorf("orchestrator is required")
	}
	inFlight := inflight.DetectInFlight(o.Project)
	execPlan, err := o.BuildExecutionPlan(planner.ExecutionPlanOptions{
		Mode: planner.PlanModeLocal,
	})
	if err != nil {
		return nil, inFlight, deploySession{}, err
	}
	return execPlan, inFlight, resolveDeploySession(execPlan, inFlight, o.Project), nil
}

func deployNetworkFoundationAudit(o *deploy.Orchestrator) func(context.Context) (*planner.NetworkFoundationAuditResult, error) {
	if defaults.E2EStubAWSEnabled() {
		return func(context.Context) (*planner.NetworkFoundationAuditResult, error) {
			return &planner.NetworkFoundationAuditResult{PublicRoutingReady: true}, nil
		}
	}
	return func(auditCtx context.Context) (*planner.NetworkFoundationAuditResult, error) {
		return deploy.AuditNetworkFoundation(auditCtx, o)
	}
}
