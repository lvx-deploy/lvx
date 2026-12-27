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

package aws

import (
	"testing"

	"lvx-deploy/internal/defaults"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/plan"
)

func TestCloudWatchRetentionDefaults(t *testing.T) {
	if defaults.CloudWatchStagingLogRetentionDays != 3 {
		t.Fatalf("staging retention = %d, want 3", defaults.CloudWatchStagingLogRetentionDays)
	}
	if defaults.CloudWatchServiceLogRetentionDays != 7 {
		t.Fatalf("service retention = %d, want 7", defaults.CloudWatchServiceLogRetentionDays)
	}
}

func TestRemainingModels(t *testing.T) {
	project := &types.Project{
		Assets: types.ProjectAssets{
			Models: []plan.Model{
				{Component: plan.Component{ID: "mdl-a", OnDeploy: common.ActionDelete}},
				{Component: plan.Component{ID: "mdl-b", OnDeploy: common.ActionUpdate}},
				{Component: plan.Component{ID: "mdl-c"}},
			},
		},
	}
	if got := remainingModels(project, "mdl-a"); got != 2 {
		t.Fatalf("remainingModels(mdl-a) = %d, want 2", got)
	}
	if got := remainingModels(project, "mdl-b"); got != 1 {
		t.Fatalf("remainingModels(mdl-b) = %d, want 1", got)
	}
	if got := remainingModels(project, "mdl-c"); got != 1 {
		t.Fatalf("remainingModels(mdl-c) = %d, want 1", got)
	}
	if got := remainingModels(project, "mdl-missing"); got != 2 {
		t.Fatalf("remainingModels(missing) = %d, want 2", got)
	}
}
