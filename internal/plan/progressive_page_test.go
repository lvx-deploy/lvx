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
	"testing"

	"lvx-deploy/internal/planner"
	plantypes "lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

func TestChecksQuota(t *testing.T) {
	launch := &planner.ExecutionPlan{Diff: &planner.DiffResult{
		Images: planner.ImageDiff{ToBuild: []plantypes.Image{{}}},
	}}
	idle := &planner.ExecutionPlan{Diff: &planner.DiffResult{}}
	bound := state.Project{Provider: state.ProjectProvider{AWS: &state.ProviderAWS{
		AccountID:         "111",
		AutomationRoleARN: "arn:aws:iam::111:role/LvxDeployAutomationRole-prj-test",
	}}}

	if ChecksQuota(nil, bound) {
		t.Fatal("nil execution plan should skip quota checks")
	}
	if ChecksQuota(idle, bound) {
		t.Fatal("plan with nothing to launch should skip quota checks")
	}
	if ChecksQuota(launch, state.Project{}) {
		t.Fatal("unbootstrapped project should skip quota checks")
	}
	if !ChecksQuota(launch, bound) {
		t.Fatal("bootstrapped plan that launches instances should check quotas")
	}
}
