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

package projectstatus

import (
	"strings"
	"testing"

	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/state"
)

func TestInFlightDeleteBlockers_StagingWorker(t *testing.T) {
	stateProj := state.Project{
		Provider: state.ProjectProvider{
			AWS: &state.ProviderAWS{
				TempEC2Workers: state.StagingWorkers{
					ModelStaging: common.StagingQueue{
						Worker: &common.StagingWorkerSnapshot{
							InstanceID: "i-abc",
							Status:     common.StagingWorkerStatusRunning,
						},
					},
				},
			},
		},
	}
	blockers := DeleteBlockers(types.Project{}, stateProj)
	if len(blockers) != 1 {
		t.Fatalf("expected 1 blocker, got %d", len(blockers))
	}
}

func TestInFlightDeleteBlockers_DeployingService(t *testing.T) {
	project := types.Project{
		Services: []types.Service{{
			ID:    "srv-test1234",
			Plan:  types.ServiceConfig{Name: "api"},
			State: types.ServiceState{Status: state.ServiceStatusDeploying},
		}},
	}
	blockers := DeleteBlockers(project, state.Project{})
	if len(blockers) != 1 || !strings.Contains(blockers[0].Reason, "api") {
		t.Fatalf("blockers = %#v", blockers)
	}
}
