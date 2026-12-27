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
	"strings"
	"testing"

	"lvx-deploy/internal/deploy/inflight"
	"lvx-deploy/internal/deploypolicy"
	"lvx-deploy/internal/ec2quota"
	"lvx-deploy/internal/plan"
	"lvx-deploy/internal/planner"
	plantypes "lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

func TestDeployQuotaBlockerWithoutPlanOutput(t *testing.T) {
	t.Parallel()
	execPlan := &planner.ExecutionPlan{Diff: &planner.DiffResult{}}
	assessment := deploypolicy.Assess(execPlan.Diff, []ec2quota.FamilyResult{{
		Family:  ec2quota.FamilyGVT,
		Region:  "us-west-1",
		Applied: 0,
		Needed:  12,
		Short:   true,
	}})
	if err := plan.DeployBlockerError(assessment); err == nil {
		t.Fatal("expected quota deploy blocker")
	} else if !strings.Contains(err.Error(), "this deploy needs 12") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestShouldCheckQuotaForDeploySkipsPureResume(t *testing.T) {
	t.Parallel()
	execPlan := &planner.ExecutionPlan{Diff: &planner.DiffResult{
		Images: planner.ImageDiff{ToBuild: []plantypes.Image{{}}},
	}}
	bound := state.Project{Provider: state.ProjectProvider{AWS: &state.ProviderAWS{
		AccountID:         "111",
		AutomationRoleARN: "arn:aws:iam::111:role/LvxDeployAutomationRole-prj-test",
	}}}

	if shouldCheckQuotaForDeploy(deploySession{Kind: inflight.SessionResume}, execPlan, bound) {
		t.Fatal("pure resume must not double-count already-running in-flight capacity")
	}
	if !shouldCheckQuotaForDeploy(deploySession{Kind: inflight.SessionApply}, execPlan, bound) {
		t.Fatal("apply session that launches capacity must retain the quota gate")
	}
}
