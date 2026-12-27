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
	"errors"
	"testing"

	"lvx-deploy/internal/deploy"
	"lvx-deploy/internal/planner"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/state"
)

func TestDeployAuditUpdatesObservedReadinessWithoutReplacingResources(t *testing.T) {
	o := testOrchestratorForDeployAudit(t)
	o.Project.Network.State.AWS = &types.NetworkStateAWS{Foundation: types.NetworkStateAWSFoundation{VPC: types.NetworkStateAWSVPC{ID: "vpc-view"}}}
	o.StateProject.Network = state.Network{Status: state.NetworkStatusFoundationReady, AWS: &state.NetworkAWS{Foundation: state.NetworkAWSFoundation{VPC: state.NetworkVPC{ID: "vpc-observed"}}}}
	_, _, err := buildDeployExecutionPlanWithAudit(o, true, false, func(context.Context) (*planner.NetworkFoundationAuditResult, error) {
		return &planner.NetworkFoundationAuditResult{PublicRoutingReady: true}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if o.StateProject.Network.AWS.Foundation.VPC.ID != "vpc-observed" || o.StateProject.Network.AWS.Foundation.Readiness.PublicRouting != state.PublicRoutingReady {
		t.Fatalf("audit did not retain observed resources and readiness: %+v", o.StateProject.Network.AWS.Foundation)
	}
}

func testOrchestratorForDeployAudit(t *testing.T) *deploy.Orchestrator {
	t.Helper()
	return &deploy.Orchestrator{
		Project: &types.Project{
			ID: "prj-test1234",
			Network: &types.Network{
				Plan: types.NetworkConfig{
					Foundation: types.NetworkFoundationConfig{
						Enabled:   true,
						CIDR:      "10.77.0.0/16",
						ZoneCount: 2,
						OnDeploy:  common.ActionCreate,
					},
				},
			},
		},
		StateProject: testObserved(&types.Project{ID: "prj-test1234"}),
	}
}

func TestBuildDeployExecutionPlan_DryRunFallsBackWhenAuditFails(t *testing.T) {
	t.Parallel()

	o := testOrchestratorForDeployAudit(t)
	auditErr := errors.New("ec2:DescribeSubnets throttle")
	_, planLocalOnly, err := buildDeployExecutionPlanWithAudit(o, true, true, func(context.Context) (*planner.NetworkFoundationAuditResult, error) {
		return nil, auditErr
	})
	if err != nil {
		t.Fatalf("expected dry-run fallback, got %v", err)
	}
	if !planLocalOnly {
		t.Fatal("expected planLocalOnly after audit failure on dry-run")
	}
}

func TestBuildDeployExecutionPlan_RealDeployFailsWhenAuditFails(t *testing.T) {
	t.Parallel()

	o := testOrchestratorForDeployAudit(t)
	auditErr := errors.New("ec2:DescribeSubnets throttle")
	_, _, err := buildDeployExecutionPlanWithAudit(o, true, false, func(context.Context) (*planner.NetworkFoundationAuditResult, error) {
		return nil, auditErr
	})
	if err == nil {
		t.Fatal("expected error when audit fails on real deploy path")
	}
}
