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
	"testing"

	"lvx-deploy/internal/deploy/pipeline"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/plan"
)

func TestOperationProjectionFollowsMixedDeploymentPhases(t *testing.T) {
	diff := &DiffResult{
		Network:   NetworkDiff{ToCreateFoundation: &types.Network{}},
		Keys:      KeyDiff{ToDestroy: []types.Key{{ID: "key-old"}}, ToCreate: []types.Key{{ID: "key-new"}}},
		Endpoints: EndpointDiff{ToDestroy: []types.Endpoint{{ID: "ept-old"}}, ToCreate: []types.Endpoint{{ID: "ept-new"}}},
		Services:  ServiceDiff{ToDestroy: []types.Service{{ID: "srv-old"}}, ToCreate: []types.Service{{ID: "srv-new"}}},
		Models:    ModelDiff{ToDestroy: []plan.Model{{Component: plan.ComponentID("mdl-old")}}},
	}
	ops := (&Planner{diff: diff}).buildOperationOrder()
	want := []pipeline.ID{pipeline.Foundation, pipeline.KeyDelete, pipeline.EndpointDelete, pipeline.Services, pipeline.Services, pipeline.ModelDelete, pipeline.EndpointApply, pipeline.KeyApply}
	if len(ops) != len(want) {
		t.Fatalf("operations=%+v", ops)
	}
	for i, op := range ops {
		if op.Phase != want[i] || op.Number != i+1 || op.Total != len(want) {
			t.Fatalf("operation %d = %+v, want phase %s and %d/%d", i, op, want[i], i+1, len(want))
		}
	}
}

func TestFoundationUpdateRunsInFoundationPhaseWithoutDuplicateCreate(t *testing.T) {
	foundation := &types.Network{}
	p := &Planner{diff: &DiffResult{Network: NetworkDiff{ToUpdate: foundation}}}
	ops := p.buildOperationOrder()
	if len(ops) != 1 || ops[0].Phase != pipeline.Foundation || ops[0].ComponentID != NetworkFoundationComponentID {
		t.Fatalf("foundation update projection = %+v", ops)
	}
	if !(&ExecutionPlan{Diff: p.diff, Operations: ops}).HasNetworkFoundationWork() {
		t.Fatal("foundation update would not execute")
	}
	p.diff.Network.ToCreateFoundation = foundation
	ops = p.buildOperationOrder()
	if len(ops) != 1 || ops[0].Phase != pipeline.Foundation || ops[0].Action != common.ActionCreate {
		t.Fatalf("foundation create/update should be one operation: %+v", ops)
	}
	if got := p.diff.OperationCount(); got != len(ops) {
		t.Fatalf("projected operation count = %d, want %d", got, len(ops))
	}
}
