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

	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/plan"
)

func TestDiffResult_OperationCount_StagingWorkerAndModelStage(t *testing.T) {
	diff := &DiffResult{
		Models: ModelDiff{
			ToStage: []plan.Model{
				{Component: plan.Component{ID: "mdl-test1234", Name: "test"}},
			},
			NeedsWorkerCreate: true,
		},
	}
	const want = 2
	if got := diff.OperationCount(); got != want {
		t.Fatalf("OperationCount() = %d, want %d", got, want)
	}

	p := &Planner{diff: diff, plan: &types.Project{}}
	ops := p.BuildOperations()
	if len(ops) != want {
		t.Fatalf("len(BuildOperations()) = %d, want %d", len(ops), want)
	}
	for i, op := range ops {
		if op.Total != want {
			t.Fatalf("ops[%d].Total = %d, want %d", i, op.Total, want)
		}
	}
}
