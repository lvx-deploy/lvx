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
	"reflect"
	"strings"
	"testing"

	"lvx-deploy/internal/clioutput"
	"lvx-deploy/internal/clioutput/styles"
	"lvx-deploy/internal/planner"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
	plantypes "lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

func TestPlanSteps_ServiceUpdateElasticMaxOnly(t *testing.T) {
	planSvc := types.Service{
		ID:       "srv-1",
		OnDeploy: common.ActionUpdate,
		Plan: types.ServiceConfig{
			Name:    "tinyll",
			Scaling: plantypes.ServiceScaling{MinInstances: 1, MaxInstances: 10, ConcurrencyTarget: 1.8},
		},
	}
	stateSvc := types.Service{
		ID: "srv-1",
		Plan: types.ServiceConfig{
			Scaling: plantypes.ServiceScaling{MinInstances: 1, MaxInstances: 10, ConcurrencyTarget: 1.8},
		},
		State: types.ServiceState{
			Status:            state.ServiceStatusActive,
			ReconciledLogging: &state.ServiceReconciledLogging{UsageEnabled: true, UsageRetentionDays: 7},
			ReconciledScaling: &state.ServiceReconciledScaling{
				MinInstances:      1,
				MaxInstances:      5,
				ConcurrencyTarget: 1.8,
			},
			DeployJournal: &state.AWSDeployJournal{
				Resources: map[string]state.AWSDeployResource{
					types.ResourceKeyServiceASG:           {Name: "asg-tinyll"},
					types.ResourceKeyServiceUsageLogGroup: {Name: "/lvx-deploy/prj-1/service/srv-1/usage"},
				},
			},
		},
	}
	ept := types.Endpoint{
		ID:   "ept-1",
		Plan: types.EndpointConfig{ServiceID: "srv-1"},
		State: state.Endpoint{
			AWS: &state.EndpointAWS{ListenerRuleARN: "arn:rule:1"},
		},
	}
	diff := &planner.DiffResult{
		Plan:  &types.Project{ID: "prj-1", Services: []types.Service{planSvc}, Endpoints: []types.Endpoint{ept}},
		State: &types.Project{ID: "prj-1", Services: []types.Service{stateSvc}, Endpoints: []types.Endpoint{ept}},
		Services: planner.ServiceDiff{
			ToUpdate: []types.Service{planSvc},
		},
	}
	op := planner.Operation{
		Action:        common.ActionUpdate,
		ComponentType: common.ComponentKindService,
		ComponentID:   "srv-1",
		ComponentName: "tinyll (srv-1)",
	}
	opts := PlanStepsOptions{Diff: diff, Verbose: true}
	steps := PlanStepsForOperation(op, opts)
	if len(steps) != 1 {
		t.Fatalf("steps=%d want 1 ASG substep; got %v", len(steps), stepDisplays(steps))
	}
	if steps[0].Key != types.StepAWSServiceCreateASG {
		t.Fatalf("first step key=%q", steps[0].Key)
	}
	if steps[0].Mark != clioutput.CheckboxPending {
		t.Fatalf("ASG mark=%v want pending", steps[0].Mark)
	}
	if !strings.Contains(steps[0].Display, "Update auto-scaling") {
		t.Fatalf("display=%q", steps[0].Display)
	}

	f := &Formatter{diff: diff, verbose: true, sty: styles.New(true)}
	got := f.renderOperation(op)
	if strings.Contains(got, "(ℹ)") {
		t.Fatalf("order of operations must not include info lines:\n%s", got)
	}
	if strings.Contains(got, "Create temporary listener") {
		t.Fatalf("unexpected bootstrap line:\n%s", got)
	}
	if strings.Contains(got, "Create IAM") {
		t.Fatalf("unexpected create infra lines:\n%s", got)
	}
	if !strings.Contains(got, "Update auto-scaling group capacity") {
		t.Fatalf("missing capacity step line:\n%s", got)
	}
}

func TestPlanSteps_ServiceUpdateScaleDownToZeroNoInfoSubstep(t *testing.T) {
	planSvc := types.Service{
		ID:       "srv-1",
		OnDeploy: common.ActionUpdate,
		Plan: types.ServiceConfig{
			Scaling: plantypes.ServiceScaling{MinInstances: 0, MaxInstances: 0},
		},
	}
	stateSvc := types.Service{
		ID: "srv-1",
		State: types.ServiceState{
			Status:            state.ServiceStatusActive,
			ReconciledLogging: &state.ServiceReconciledLogging{UsageEnabled: true, UsageRetentionDays: 7},
			ReconciledScaling: &state.ServiceReconciledScaling{
				MinInstances: 1,
				MaxInstances: 1,
			},
			DeployJournal: &state.AWSDeployJournal{
				Resources: map[string]state.AWSDeployResource{
					types.ResourceKeyServiceASG:           {Name: "asg-1"},
					types.ResourceKeyServiceUsageLogGroup: {Name: "/lvx-deploy/prj-1/service/srv-1/usage"},
				},
			},
		},
	}
	diff := &planner.DiffResult{
		Plan:  &types.Project{Services: []types.Service{planSvc}},
		State: &types.Project{Services: []types.Service{stateSvc}},
		Services: planner.ServiceDiff{
			ToUpdate: []types.Service{planSvc},
		},
	}
	op := planner.Operation{
		Action:        common.ActionUpdate,
		ComponentType: common.ComponentKindService,
		ComponentID:   "srv-1",
	}
	opts := PlanStepsOptions{Diff: diff, Verbose: true}
	steps := PlanStepsForOperation(op, opts)
	if len(steps) != 1 {
		t.Fatalf("steps=%v want single ASG step", stepDisplays(steps))
	}
	f := &Formatter{diff: diff, verbose: true, sty: styles.New(true)}
	if strings.Contains(f.renderOperation(op), "(ℹ)") {
		t.Fatal("order of operations must not include info lines")
	}
}

func TestPlanSteps_ServiceUpdateScaleUpFromZeroNoScalingHintOnPlan(t *testing.T) {
	planSvc := types.Service{
		ID:       "srv-1",
		OnDeploy: common.ActionUpdate,
		Plan: types.ServiceConfig{
			Scaling: plantypes.ServiceScaling{MinInstances: 1, MaxInstances: 1},
		},
	}
	stateSvc := types.Service{
		ID: "srv-1",
		State: types.ServiceState{
			Status:            state.ServiceStatusActive,
			ReconciledLogging: &state.ServiceReconciledLogging{UsageEnabled: true, UsageRetentionDays: 7},
			ReconciledScaling: &state.ServiceReconciledScaling{
				MinInstances: 0,
				MaxInstances: 0,
			},
			DeployJournal: &state.AWSDeployJournal{
				Resources: map[string]state.AWSDeployResource{
					types.ResourceKeyServiceASG:           {Name: "asg-1"},
					types.ResourceKeyServiceUsageLogGroup: {Name: "/lvx-deploy/prj-1/service/srv-1/usage"},
				},
			},
		},
	}
	diff := &planner.DiffResult{
		Plan:  &types.Project{Services: []types.Service{planSvc}},
		State: &types.Project{Services: []types.Service{stateSvc}},
		Services: planner.ServiceDiff{
			ToUpdate: []types.Service{planSvc},
		},
	}
	op := planner.Operation{
		Action:        common.ActionUpdate,
		ComponentType: common.ComponentKindService,
		ComponentID:   "srv-1",
	}
	f := &Formatter{diff: diff, verbose: true, sty: styles.New(true)}
	opBlock := f.renderOperation(op)
	if strings.Contains(opBlock, "(ℹ)") || strings.Contains(opBlock, "10–20+ min on GPU") {
		t.Fatalf("info must not appear under order of operations:\n%s", opBlock)
	}
	got := f.Format()
	if strings.Contains(got, "New instance(s) launch") || strings.Contains(got, "10–20+ min on GPU") {
		t.Fatalf("scaling hints belong on service edit, not lvx plan:\n%s", got)
	}
}

func TestPlanSteps_ServiceUpdateReconciledMatchesEmpty(t *testing.T) {
	planSvc := types.Service{
		ID:       "srv-1",
		OnDeploy: common.ActionUpdate,
		Plan: types.ServiceConfig{
			Scaling: plantypes.ServiceScaling{MinInstances: 2, MaxInstances: 2},
		},
	}
	stateSvc := types.Service{
		ID: "srv-1",
		State: types.ServiceState{
			Status:            state.ServiceStatusActive,
			ReconciledLogging: &state.ServiceReconciledLogging{UsageEnabled: true, UsageRetentionDays: 7},
			ReconciledScaling: &state.ServiceReconciledScaling{
				MinInstances:      2,
				MaxInstances:      2,
				ConcurrencyTarget: 0,
			},
			DeployJournal: &state.AWSDeployJournal{
				Resources: map[string]state.AWSDeployResource{
					types.ResourceKeyServiceASG:           {Name: "asg-1"},
					types.ResourceKeyServiceUsageLogGroup: {Name: "/lvx-deploy/prj-1/service/srv-1/usage"},
				},
			},
		},
	}
	diff := &planner.DiffResult{
		Plan:  &types.Project{Services: []types.Service{planSvc}},
		State: &types.Project{Services: []types.Service{stateSvc}},
	}
	op := planner.Operation{
		Action:        common.ActionUpdate,
		ComponentType: common.ComponentKindService,
		ComponentID:   "srv-1",
	}
	steps := PlanStepsForOperation(op, PlanStepsOptions{Diff: diff, Verbose: true})
	if len(steps) != 0 {
		t.Fatalf("expected no pending steps when reconciled matches plan, got %v", stepDisplays(steps))
	}
}

func TestPlanSteps_ServiceUpdateUsageLogGroup(t *testing.T) {
	off := false
	enabled7 := &state.ServiceReconciledLogging{UsageEnabled: true, UsageRetentionDays: 7}
	tests := []struct {
		name       string
		logging    plantypes.ServiceLogging
		reconciled *state.ServiceReconciledLogging
		wantStep   bool
	}{
		{
			name:     "service deployed before usage logging shows the step",
			wantStep: true,
		},
		{
			name:       "matching record has nothing pending",
			reconciled: enabled7,
		},
		{
			name:       "retention change is pending",
			logging:    plantypes.ServiceLogging{Usage: plantypes.UsageLogging{RetentionDays: 30}},
			reconciled: enabled7,
			wantStep:   true,
		},
		{
			name:       "re-enabling after a disable is pending",
			reconciled: &state.ServiceReconciledLogging{UsageEnabled: false, UsageRetentionDays: 7},
			wantStep:   true,
		},
		{
			name:       "disabling creates nothing, so no step",
			logging:    plantypes.ServiceLogging{Usage: plantypes.UsageLogging{Enabled: &off}},
			reconciled: enabled7,
		},
		{
			name:    "disabled service deployed before usage logging shows nothing",
			logging: plantypes.ServiceLogging{Usage: plantypes.UsageLogging{Enabled: &off}},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			planSvc := types.Service{
				ID:       "srv-1",
				OnDeploy: common.ActionUpdate,
				Plan: types.ServiceConfig{
					Scaling: plantypes.ServiceScaling{MinInstances: 2, MaxInstances: 2},
					Logging: tt.logging,
				},
			}
			stateSvc := types.Service{
				ID: "srv-1",
				State: types.ServiceState{
					Status:            state.ServiceStatusActive,
					ReconciledScaling: &state.ServiceReconciledScaling{MinInstances: 2, MaxInstances: 2},
					ReconciledLogging: tt.reconciled,
					DeployJournal: &state.AWSDeployJournal{Resources: map[string]state.AWSDeployResource{
						types.ResourceKeyServiceASG: {Name: "asg-1"},
					}},
				},
			}
			diff := &planner.DiffResult{
				Plan:  &types.Project{Services: []types.Service{planSvc}},
				State: &types.Project{Services: []types.Service{stateSvc}},
			}
			op := planner.Operation{
				Action:        common.ActionUpdate,
				ComponentType: common.ComponentKindService,
				ComponentID:   "srv-1",
			}
			got := stepDisplays(PlanStepsForOperation(op, PlanStepsOptions{Diff: diff, Verbose: true}))
			want := []string{}
			if tt.wantStep {
				want = []string{types.ServiceStepUpdateDisplayName[types.StepAWSServiceUsageLogsReconcile]}
			}
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("steps = %v, want %v", got, want)
			}
		})
	}
}

func stepDisplays(steps []PlanStep) []string {
	out := make([]string, len(steps))
	for i, s := range steps {
		out[i] = s.Display
	}
	return out
}
