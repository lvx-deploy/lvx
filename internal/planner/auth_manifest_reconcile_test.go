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
	"time"

	"lvx-deploy/internal/authmanifest"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/state"
)

func TestBuildExecutionPlan_StandaloneAuthManifestReconciliation(t *testing.T) {
	project, deployed := authManifestPlannerProjects()
	execPlan, err := BuildExecutionPlan(project, deployed, ExecutionPlanOptions{Mode: PlanModeLocal})
	if err != nil {
		t.Fatal(err)
	}
	if !execPlan.NeedsAuthManifestSync() {
		t.Fatal("expected pending auth manifest reconciliation")
	}
	if len(execPlan.Operations) != 1 {
		t.Fatalf("operations = %+v", execPlan.Operations)
	}
	op := execPlan.Operations[0]
	if op.ComponentType != common.ComponentKindAuthManifest || op.ComponentID != AuthManifestsComponentID {
		t.Fatalf("operation = %+v", op)
	}
}

func TestBuildExecutionPlan_ReconciledAuthManifestIsNoOp(t *testing.T) {
	project, deployed := authManifestPlannerProjects()
	manifest := authmanifest.Build(*project, time.Unix(0, 0))["srv-1"]
	deployed.Services[0].State.ReconciledAuthManifest = &state.ServiceReconciledAuthManifest{
		Fingerprint: authmanifest.Fingerprint(manifest),
		Revision:    123,
	}
	execPlan, err := BuildExecutionPlan(project, deployed, ExecutionPlanOptions{Mode: PlanModeLocal})
	if err != nil {
		t.Fatal(err)
	}
	if execPlan.NeedsAuthManifestSync() || len(execPlan.Operations) != 0 {
		t.Fatalf("reconciled plan = %+v", execPlan)
	}
}

func authManifestPlannerProjects() (*types.Project, *types.Project) {
	service := types.Service{ID: "srv-1", State: types.ServiceState{Status: state.ServiceStatusActive}}
	project := &types.Project{
		Services:  []types.Service{service},
		Endpoints: []types.Endpoint{{ID: "ept-1", Plan: types.EndpointConfig{ServiceID: "srv-1"}}},
		Keys: []types.Key{{
			ID:   "key-1",
			Plan: types.KeyConfig{EndpointID: "ept-1", RateLimitPerMin: 60},
			State: state.Key{Status: state.KeyStatusActive, AWS: &state.KeyAWS{
				SecretARN: "arn:secret:key-1", SecretRevision: 1,
			}},
		}},
	}
	deployed := &types.Project{
		StateProvider: state.ProjectProvider{AWS: &state.ProviderAWS{Storage: state.Storage{BucketName: "bucket"}}},
		Services:      []types.Service{service},
	}
	return project, deployed
}
