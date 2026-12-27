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

package deploy

import (
	"testing"

	"lvx-deploy/internal/deploy/pipeline"
	"lvx-deploy/internal/planner"
)

func TestPipelineConditionsAreBound(t *testing.T) {
	o := &Orchestrator{ExecutionPlan: &planner.ExecutionPlan{Diff: &planner.DiffResult{}}}
	for _, phase := range pipeline.Sequence() {
		if _, err := o.phaseApplicable(phase.Condition, false, false); err != nil {
			t.Fatalf("phase %s: %v", phase.ID, err)
		}
	}
	if _, err := o.phaseApplicable("unknown", false, false); err == nil {
		t.Fatal("unknown phase condition was silently accepted")
	}
}
