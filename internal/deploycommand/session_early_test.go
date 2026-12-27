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

	"lvx-deploy/internal/deploy"
	"lvx-deploy/internal/deploy/inflight"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

func TestClassifyDeploySessionLocal_BlockedWhenEdgeCreateDuringImageBuild(t *testing.T) {
	o := &deploy.Orchestrator{
		Project: &types.Project{
			ID: "prj-test1234",
			Network: &types.Network{
				Plan: types.NetworkConfig{
					Foundation: types.NetworkFoundationConfig{Enabled: true, CIDR: "10.77.0.0/16", ZoneCount: 2},
					Edge:       types.NetworkEdgeConfig{Enabled: true, OnDeploy: common.ActionCreate},
				},
				State: types.NetworkState{
					Status: state.NetworkStatusFoundationReady,
				},
			},
			Assets: types.ProjectAssets{
				Images: []plan.Image{{Component: plan.ComponentIDName("img-build001", "bundle")}},
				StateImages: []state.Image{{
					Component: state.ComponentID("img-build001"),
					Status:    state.ImageStatusBuilding,
					Build: state.ImageBuild{
						Status: common.StagingTaskStatusRunning,
						Worker: &common.StagingWorkerSnapshot{
							InstanceID: "i-build",
							Status:     common.StagingWorkerStatusRunning,
						},
					},
				}},
			},
		},
		StateProject: testObserved(&types.Project{}),
	}
	_, _, session, err := classifyDeploySessionLocal(o)
	if err != nil {
		t.Fatalf("classify: %v", err)
	}
	if session.Kind != inflight.SessionBlocked {
		t.Fatalf("kind = %v, want blocked", session.Kind)
	}
}
