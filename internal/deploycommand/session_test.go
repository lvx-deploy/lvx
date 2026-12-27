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
	"testing"

	"lvx-deploy/internal/deploy/inflight"
	"lvx-deploy/internal/planner"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/state"
)

func TestResolveDeploySession_ResumesWhenDownstreamOpsDeferred(t *testing.T) {
	inFlight := inflight.Report{
		ImageBuilds: []inflight.Item{{ID: "img-11111111"}},
	}
	execPlan := &planner.ExecutionPlan{
		Operations: []planner.Operation{{
			Action:        common.ActionCreate,
			ComponentType: common.ComponentKindService,
			ComponentID:   "srv-new00001",
			Component: types.Service{
				ID: "srv-new00001",
				Plan: types.ServiceConfig{
					ImageID: "img-11111111",
				},
			},
		}},
	}
	project := &types.Project{
		Services: []types.Service{{
			ID: "srv-new00001",
			Plan: types.ServiceConfig{
				ImageID: "img-11111111",
			},
		}},
		Assets: types.ProjectAssets{
			StateImages: []state.Image{{
				Component: state.ComponentID("img-11111111"),
				Status:    state.ImageStatusBuilding,
			}},
		},
	}
	s := resolveDeploySession(execPlan, inFlight, project)
	if s.Kind != inflight.SessionResume {
		t.Fatalf("kind = %v, want resume", s.Kind)
	}
	if !s.ShouldDeploy {
		t.Fatal("expected ShouldDeploy for resume session")
	}
}
