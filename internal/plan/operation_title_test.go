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
	"lvx-deploy/internal/types/common"
)

func TestOperationTitle(t *testing.T) {
	tests := []struct {
		name string
		op   planner.Operation
		want string
	}{
		{
			name: "network foundation delete",
			op:   planner.Operation{Action: common.ActionDelete, ComponentType: common.ComponentKindNetwork, ComponentID: planner.NetworkFoundationComponentID, ComponentName: "foundation"},
			want: "Delete network foundation",
		},
		{
			name: "network foundation repair",
			op:   planner.Operation{Action: common.ActionRepair, ComponentType: common.ComponentKindNetwork, ComponentID: planner.NetworkFoundationRepairComponentID, ComponentName: "foundation repair"},
			want: "Repair network foundation",
		},
		{
			name: "network edge delete",
			op:   planner.Operation{Action: common.ActionDelete, ComponentType: common.ComponentKindNetwork, ComponentID: planner.NetworkEdgeComponentID, ComponentName: "edge"},
			want: "Delete network edge",
		},
		{
			name: "network update without id",
			op:   planner.Operation{Action: common.ActionUpdate, ComponentType: common.ComponentKindNetwork, ComponentName: "network"},
			want: "Update network foundation",
		},
		{
			name: "project storage",
			op:   planner.Operation{Action: common.ActionCreate, ComponentType: common.ComponentKindProjectStorage, ComponentID: planner.ProjectStorageComponentID},
			want: "Create project storage bucket",
		},
		{
			name: "docker hub credential",
			op:   planner.Operation{Action: common.ActionCreate, ComponentType: common.ComponentKindCredentials, ComponentID: planner.DockerHubCredentialsComponentID},
			want: "Create Docker Hub credential",
		},
		{
			name: "hugging face credential delete",
			op:   planner.Operation{Action: common.ActionDelete, ComponentType: common.ComponentKindCredentials, ComponentID: planner.HuggingFaceCredentialsComponentID},
			want: "Delete Hugging Face credential",
		},
		{
			name: "model stage",
			op:   planner.Operation{Action: common.ActionStaging, ComponentType: common.ComponentKindModel, ComponentID: "mdl-1", ComponentName: "weights"},
			want: "Stage model weights (mdl-1)",
		},
		{
			name: "model delete",
			op:   planner.Operation{Action: common.ActionDelete, ComponentType: common.ComponentKindModel, ComponentID: "mdl-1", ComponentName: "weights"},
			want: "Delete model weights (mdl-1)",
		},
		{
			name: "staging worker",
			op:   planner.Operation{Action: common.ActionStaging, ComponentType: common.ComponentKindStagingWorker, ComponentID: planner.ModelStagingWorkerComponentID},
			want: "Launch model staging ephemeral worker",
		},
		{
			name: "image build",
			op:   planner.Operation{Action: common.ActionStaging, ComponentType: common.ComponentKindImage, ComponentID: "img-1", ComponentName: "tiny"},
			want: "Build image tiny (img-1)",
		},
		{
			name: "key rotate",
			op:   planner.Operation{Action: common.ActionRotate, ComponentType: common.ComponentKindKey, ComponentID: "key-1", ComponentName: "api"},
			want: "Rotate key api (key-1)",
		},
		{
			name: "endpoint rewire",
			op:   planner.Operation{Action: common.ActionUpdate, ComponentType: common.ComponentKindEndpoint, ComponentID: "ept-1", ComponentName: "api", Rewire: true},
			want: "Update endpoint api (ept-1) routing",
		},
		{
			name: "unnamed endpoint update",
			op:   planner.Operation{Action: common.ActionUpdate, ComponentType: common.ComponentKindEndpoint, ComponentID: "ept-1"},
			want: "Update endpoint ept-1",
		},
		{
			name: "project shell delete",
			op:   projectDeleteShellOperation(),
			want: "Delete project bucket, workers, and IAM",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := operationTitle(tt.op, nil); got != tt.want {
				t.Fatalf("operationTitle() = %q, want %q", got, tt.want)
			}
		})
	}
}
