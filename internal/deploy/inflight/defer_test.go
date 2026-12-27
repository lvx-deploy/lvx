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

package inflight

import (
	"testing"

	"lvx-deploy/internal/planner"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/state"
)

func TestClassifyDeploySession_ImageBuildFullStackDeferred(t *testing.T) {
	inFlight := imageInFlight("img-11111111")
	project := &types.Project{
		Services: []types.Service{{
			ID:   "srv-1",
			Plan: types.ServiceConfig{ImageID: "img-11111111"},
		}},
		Endpoints: []types.Endpoint{{
			ID:   "ept-1",
			Plan: types.EndpointConfig{ServiceID: "srv-1"},
		}},
		Keys: []types.Key{{
			ID:   "key-1",
			Plan: types.KeyConfig{EndpointID: "ept-1"},
		}},
		Assets: types.ProjectAssets{
			StateImages: []state.Image{{
				Component: state.ComponentID("img-11111111"),
				Status:    state.ImageStatusBuilding,
			}},
		},
	}
	execPlan := &planner.ExecutionPlan{
		Operations: []planner.Operation{
			{
				Action:        common.ActionStaging,
				ComponentType: common.ComponentKindImage,
				ComponentID:   "img-11111111",
			},
			{
				Action:        common.ActionCreate,
				ComponentType: common.ComponentKindService,
				ComponentID:   "srv-1",
				Component:     project.Services[0],
			},
			{
				Action:        common.ActionCreate,
				ComponentType: common.ComponentKindEndpoint,
				ComponentID:   "ept-1",
				Component:     project.Endpoints[0],
			},
			{
				Action:        common.ActionCreate,
				ComponentType: common.ComponentKindKey,
				ComponentID:   "key-1",
				Component:     project.Keys[0],
			},
		},
	}
	if got := ClassifyDeploySession(execPlan, inFlight, project); got != SessionResume {
		t.Fatalf("ClassifyDeploySession() = %v, want SessionResume", got)
	}
}
