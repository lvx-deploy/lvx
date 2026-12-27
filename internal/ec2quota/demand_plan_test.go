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

package ec2quota

import (
	"testing"

	"lvx-deploy/internal/planner"
	"lvx-deploy/internal/types"
	plantypes "lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

func TestHasLaunchCapacityWork(t *testing.T) {
	t.Parallel()

	buildExec := func(mutate func(*planner.DiffResult)) *planner.ExecutionPlan {
		diff := &planner.DiffResult{}
		mutate(diff)
		return &planner.ExecutionPlan{Diff: diff}
	}

	if HasLaunchCapacityWork(buildExec(func(d *planner.DiffResult) {
		d.Images.ToBuild = []plantypes.Image{{Component: plantypes.Component{ID: "img-1"}}}
	})) {
		// ok
	} else {
		t.Fatal("expected image build")
	}
	if HasLaunchCapacityWork(buildExec(func(d *planner.DiffResult) {
		d.Models.NeedsWorkerCreate = true
	})) {
		// ok
	} else {
		t.Fatal("expected model staging")
	}
	if HasLaunchCapacityWork(buildExec(func(d *planner.DiffResult) {})) {
		t.Fatal("expected false for empty diff")
	}
}

func TestDemandFromExecutionPlan_serviceUpdateDeltaOnly(t *testing.T) {
	t.Parallel()

	exec := &planner.ExecutionPlan{
		Diff: &planner.DiffResult{
			Services: planner.ServiceDiff{
				ToUpdate: []types.Service{{
					ID: "srv-1",
					Plan: types.ServiceConfig{
						Scaling: plantypes.ServiceScaling{MinInstances: 1, MaxInstances: 3},
					},
					State: types.ServiceState{
						ReconciledScaling: &state.ServiceReconciledScaling{MaxInstances: 3},
					},
				}},
			},
		},
	}
	_, ok := DemandFromExecutionPlan(exec, &types.Project{}, "us-west-2")
	if ok {
		t.Fatal("expected no launch work when max unchanged")
	}
}

func TestDemandFromExecutionPlanUsesResolvedStagingWorker(t *testing.T) {
	project := &types.Project{ModelStagingWorkerType: "c6i.2xlarge", ModelStagingWorkerVCPUs: 8}
	exec := &planner.ExecutionPlan{Diff: &planner.DiffResult{Models: planner.ModelDiff{NeedsWorkerCreate: true}}}
	in, ok := DemandFromExecutionPlan(exec, project, "us-west-2")
	if !ok || in.ModelStaging.InstanceType != "c6i.2xlarge" || in.ModelStaging.VCPUs != 8 {
		t.Fatalf("demand = %+v, ok = %v", in.ModelStaging, ok)
	}
	in.AppliedByFamily = map[Family]int{FamilyStandard: 8}
	result := resultForFamily(t, EvaluateDemand(in), FamilyStandard)
	if result == nil || result.Needed != 8 || result.Short || result.Incomplete {
		t.Fatalf("result = %+v", result)
	}
}
