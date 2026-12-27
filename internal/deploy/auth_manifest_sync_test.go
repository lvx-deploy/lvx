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

	"lvx-deploy/internal/planner"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
	plantypes "lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

func TestNeedsPreServiceAuthManifestSync_ScaleToZeroSkips(t *testing.T) {
	project := scalingUpdateProject(1, 1, 0, 0)
	diff := &planner.DiffResult{
		Services: planner.ServiceDiff{ToUpdate: []types.Service{project.Services[0]}},
		State:    projectWithBucket(),
	}
	if NeedsPreServiceAuthManifestSync(diff, project, false) {
		t.Fatal("expected no pre-service auth sync for scale-to-zero UPDATE")
	}
}

func TestNeedsPreServiceAuthManifestSync_ServiceCreate(t *testing.T) {
	project := &types.Project{
		ID: "prj-1",
		Services: []types.Service{{
			ID:       "srv-1",
			OnDeploy: common.ActionCreate,
			Plan:     types.ServiceConfig{Name: "api"},
		}},
	}
	diff := &planner.DiffResult{
		Services: planner.ServiceDiff{ToCreate: []types.Service{project.Services[0]}},
		State:    projectWithBucket(),
	}
	if !NeedsPreServiceAuthManifestSync(diff, project, false) {
		t.Fatal("expected sync before new service")
	}

	diff.State = &types.Project{}
	if NeedsPreServiceAuthManifestSync(diff, project, false) {
		t.Fatal("unexpected sync without existing or planned storage")
	}
	diff.ProjectStorage.NeedsBucket = true
	if !NeedsPreServiceAuthManifestSync(diff, project, false) {
		t.Fatal("expected sync when the same deployment creates project storage")
	}
}

func TestNeedsPreServiceAuthManifestSync_AfterEndpointDelete(t *testing.T) {
	project := &types.Project{
		ID: "prj-1",
		Services: []types.Service{{
			ID: "srv-1",
			Plan: types.ServiceConfig{
				Scaling: plantypes.ServiceScaling{MinInstances: 1, MaxInstances: 1},
			},
			State: types.ServiceState{
				Status:            state.ServiceStatusActive,
				ReconciledLogging: &state.ServiceReconciledLogging{UsageEnabled: true, UsageRetentionDays: 7},
				ReconciledScaling: &state.ServiceReconciledScaling{
					MinInstances: 1,
					MaxInstances: 1,
				},
			},
		}},
	}
	diff := &planner.DiffResult{
		State: projectWithBucket(),
	}
	if !NeedsPreServiceAuthManifestSync(diff, project, true) {
		t.Fatal("expected sync after key/endpoint deletes")
	}
}

func TestNeedsPreServiceAuthManifestSync_EndpointRetargetOnlySkips(t *testing.T) {
	project := &types.Project{
		ID: "prj-1",
		Services: []types.Service{
			{ID: "srv-old", State: types.ServiceState{Status: state.ServiceStatusActive}},
			{ID: "srv-new", State: types.ServiceState{Status: state.ServiceStatusActive}},
		},
		Endpoints: []types.Endpoint{{
			ID:       "ept-1",
			OnDeploy: common.ActionUpdate,
			Plan:     types.EndpointConfig{ServiceID: "srv-new"},
		}},
	}
	diff := &planner.DiffResult{
		Endpoints: planner.EndpointDiff{
			ToUpdate: []types.Endpoint{project.Endpoints[0]},
		},
		State: projectWithBucket(),
	}
	if NeedsPreServiceAuthManifestSync(diff, project, false) {
		t.Fatal("endpoint-only retarget should not require pre-service auth sync")
	}
}

func TestNeedsPreServiceAuthManifestSync_DeployingServiceUpdate(t *testing.T) {
	project := &types.Project{
		ID: "prj-1",
		Services: []types.Service{{
			ID:       "srv-1",
			OnDeploy: common.ActionUpdate,
			Plan: types.ServiceConfig{
				Scaling: plantypes.ServiceScaling{MinInstances: 0, MaxInstances: 0},
			},
			State: types.ServiceState{
				Status:            state.ServiceStatusDeploying,
				ReconciledLogging: &state.ServiceReconciledLogging{UsageEnabled: true, UsageRetentionDays: 7},
				ReconciledScaling: &state.ServiceReconciledScaling{
					MinInstances: 1,
					MaxInstances: 1,
				},
			},
		}},
	}
	diff := &planner.DiffResult{
		Services: planner.ServiceDiff{ToUpdate: []types.Service{project.Services[0]}},
		State:    projectWithBucket(),
	}
	if !NeedsPreServiceAuthManifestSync(diff, project, false) {
		t.Fatal("expected sync when service is not ACTIVE")
	}
}

func scalingUpdateProject(reconciledMin, reconciledMax, planMin, planMax int) *types.Project {
	return &types.Project{
		ID: "prj-1",
		Services: []types.Service{{
			ID:       "srv-1",
			OnDeploy: common.ActionUpdate,
			Plan: types.ServiceConfig{
				Scaling: plantypes.ServiceScaling{MinInstances: planMin, MaxInstances: planMax},
			},
			State: types.ServiceState{
				Status:            state.ServiceStatusActive,
				ReconciledLogging: &state.ServiceReconciledLogging{UsageEnabled: true, UsageRetentionDays: 7},
				ReconciledScaling: &state.ServiceReconciledScaling{
					MinInstances: reconciledMin,
					MaxInstances: reconciledMax,
				},
			},
		}},
	}
}

func projectWithBucket() *types.Project {
	return &types.Project{
		StateProvider: state.ProjectProvider{
			AWS: &state.ProviderAWS{
				Storage: state.Storage{BucketName: "lvx-bucket"},
			},
		},
	}
}

func TestNeedsPreServiceAuthManifestSync_LoggingOnlyUpdate(t *testing.T) {
	off := false
	tests := []struct {
		name       string
		logging    plantypes.ServiceLogging
		reconciled *state.ServiceReconciledLogging
		want       bool
	}{
		{
			name:       "disable writes the manifest",
			logging:    plantypes.ServiceLogging{Usage: plantypes.UsageLogging{Enabled: &off}},
			reconciled: &state.ServiceReconciledLogging{UsageEnabled: true, UsageRetentionDays: 7},
			want:       true,
		},
		{
			name:       "re-enable writes the manifest",
			reconciled: &state.ServiceReconciledLogging{UsageEnabled: false, UsageRetentionDays: 7},
			want:       true,
		},
		{
			name: "service predating usage logging is opted in by the first deploy",
			want: true,
		},
		{
			name:    "disabled service predating usage logging needs no write",
			logging: plantypes.ServiceLogging{Usage: plantypes.UsageLogging{Enabled: &off}},
		},
		{
			name:       "retention-only change does not touch the manifest",
			logging:    plantypes.ServiceLogging{Usage: plantypes.UsageLogging{RetentionDays: 30}},
			reconciled: &state.ServiceReconciledLogging{UsageEnabled: true, UsageRetentionDays: 7},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			project := scalingUpdateProject(1, 1, 1, 1) // scaling already reconciled
			project.Services[0].Plan.Logging = tt.logging
			project.Services[0].State.ReconciledLogging = tt.reconciled
			diff := &planner.DiffResult{
				Services: planner.ServiceDiff{ToUpdate: []types.Service{project.Services[0]}},
				State:    projectWithBucket(),
			}
			if got := NeedsPreServiceAuthManifestSync(diff, project, false); got != tt.want {
				t.Fatalf("NeedsPreServiceAuthManifestSync = %v, want %v", got, tt.want)
			}
		})
	}
}
