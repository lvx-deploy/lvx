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
	"lvx-deploy/internal/ec2offer"
	"lvx-deploy/internal/repository"
	"lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

func TestRefreshProjectAfterInstanceReconcile(t *testing.T) {
	planProj := plan.Project{
		ID: "prj-test1234",
		Images: []plan.Image{{
			Component:    plan.ComponentID("img-1"),
			InstanceType: "g4dn.xlarge",
			Resolved: &plan.ImageResolution{
				Architecture: "x86_64",
				Accelerator:  plan.ImageAcceleratorNVIDIA,
				GPU: &plan.ImageGPU{
					InstanceType: "g4dn.xlarge",
					Model:        "T4",
					Count:        1,
					MemoryMiB:    16384,
					VCPU:         4,
				},
			},
		}},
	}
	stateProj := state.Project{ID: "prj-test1234"}

	orch, err := deploy.NewOrchestrator(&plan.Project{
		ID: "prj-test1234",
		Images: []plan.Image{{
			Component:    plan.ComponentID("img-1"),
			InstanceType: ec2offer.DefaultGPU.Type,
		}},
	}, &stateProj)
	if err != nil {
		t.Fatal(err)
	}
	if orch.Project.Assets.Images[0].InstanceType != ec2offer.DefaultGPU.Type {
		t.Fatalf("setup instance = %q", orch.Project.Assets.Images[0].InstanceType)
	}

	providerProject := orch.Project
	if err := refreshProjectAfterInstanceReconcile(orch, planProj); err != nil {
		t.Fatal(err)
	}
	if orch.Project != providerProject || providerProject.Assets.Images[0].InstanceType != "g4dn.xlarge" {
		t.Fatal("provider-held project pointer did not receive the refreshed project")
	}
	got := orch.Project.Assets.Images[0].InstanceType
	if got != "g4dn.xlarge" {
		t.Fatalf("merged instance = %q", got)
	}

	merged, err := repository.MergeProjects(planProj, stateProj)
	if err != nil {
		t.Fatal(err)
	}
	if orch.Project.Assets.Images[0].InstanceType != merged.Assets.Images[0].InstanceType {
		t.Fatal("orchestrator project should match MergeProjects output")
	}
}
