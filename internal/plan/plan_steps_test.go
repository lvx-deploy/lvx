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
	"testing"

	"lvx-deploy/internal/planner"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
)

func TestResumeStateStepNameMatchesPlanSteps(t *testing.T) {
	diff := &planner.DiffResult{
		Plan:  &types.Project{ID: "prj-test"},
		State: &types.Project{ID: "prj-test"},
	}
	opts := PlanStepsOptions{Diff: diff, Verbose: true}

	cases := []struct {
		name string
		key  string
		op   planner.Operation
	}{
		{
			name: "service",
			key:  types.StepAWSServiceTGCreate,
			op: planner.Operation{
				Action:        common.ActionCreate,
				ComponentType: common.ComponentKindService,
			},
		},
		{
			name: "endpoint",
			key:  types.StepAWSEndpointListenerRuleCreate,
			op: planner.Operation{
				Action:        common.ActionCreate,
				ComponentType: common.ComponentKindEndpoint,
				Component:     types.Endpoint{},
			},
		},
		{
			name: "key",
			key:  types.StepAWSKeySecretEnsure,
			op: planner.Operation{
				Action:        common.ActionCreate,
				ComponentType: common.ComponentKindKey,
			},
		},
		{
			name: "network",
			key:  types.StepAWSCreateIGW,
			op: planner.Operation{
				Action:        common.ActionCreate,
				ComponentType: common.ComponentKindNetwork,
				ComponentID:   planner.NetworkFoundationComponentID,
				Component:     &types.Network{},
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			display := stepName(tc.key)
			if display == "" {
				t.Fatalf("stepName(%q) returned empty", tc.key)
			}

			steps := PlanStepsForOperation(tc.op, opts)
			if !planStepsContain(steps, tc.key, display) {
				t.Fatalf("plan steps missing resume label %q (key %q); steps: %s",
					display, tc.key, joinPlanStepDisplays(steps))
			}
		})
	}
}

func TestPlanStepsForOperation_MatchesSubstepsForDeploy(t *testing.T) {
	diff := &planner.DiffResult{
		Plan:  &types.Project{ID: "prj-test"},
		State: &types.Project{ID: "prj-test"},
	}
	opts := PlanStepsOptions{Diff: diff, Verbose: true}

	cases := []planner.Operation{
		{
			Action:        common.ActionCreate,
			ComponentType: common.ComponentKindNetwork,
			ComponentID:   planner.NetworkFoundationComponentID,
			Component:     &types.Network{},
		},
		{
			Action:        common.ActionCreate,
			ComponentType: common.ComponentKindService,
		},
		{
			Action:        common.ActionCreate,
			ComponentType: common.ComponentKindEndpoint,
			Component:     types.Endpoint{},
		},
	}

	for i, op := range cases {
		t.Run(op.ComponentType.Display(), func(t *testing.T) {
			_ = i
			substeps := SubstepsForOperation(op, SubstepsOptions{Diff: diff, Verbose: true})
			planSteps := PlanStepsForOperation(op, opts)
			if len(planSteps) != len(substeps) {
				t.Fatalf("len(plan)=%d len(substeps)=%d", len(planSteps), len(substeps))
			}
			for i := range substeps {
				if planSteps[i].Key != substeps[i].Key || planSteps[i].Display != substeps[i].Display {
					t.Fatalf("step[%d]: plan=%+v substep=%+v", i, planSteps[i], substeps[i])
				}
			}
		})
	}
}

func planStepsContain(steps []PlanStep, key, display string) bool {
	for _, step := range steps {
		if step.Key == key || step.Display == display {
			return true
		}
	}
	return false
}

func joinPlanStepDisplays(steps []PlanStep) string {
	parts := make([]string, len(steps))
	for i, s := range steps {
		parts[i] = s.Display
	}
	return strings.Join(parts, ", ")
}
