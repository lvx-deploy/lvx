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
	"lvx-deploy/internal/repository"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

func testObserved(project *types.Project) *state.Project {
	observed := repository.StateProjectFromProject(*project)
	for i := range observed.Endpoints {
		if observed.Endpoints[i].ID == "" {
			observed.Endpoints[i].ID = project.Endpoints[i].ID
		}
	}
	for i := range observed.Keys {
		if observed.Keys[i].ID == "" {
			observed.Keys[i].ID = project.Keys[i].ID
		}
	}
	return &observed
}

// attachTestWorkspace gives hand-built test orchestrators the same ownership
// invariants as NewOrchestrator without imposing unrelated plan validation.
func attachTestWorkspace(o *Orchestrator, repo repository.Repository) {
	if repo == nil {
		repo = repository.New()
	}
	if o.StateProject == nil {
		o.StateProject = &state.Project{}
	}
	var desired plan.Project
	if o.Project != nil {
		desired = cloneDesiredProject(repository.PlanFromRuntime(*o.Project))
	}
	o.workspace = &deploymentWorkspace{desired: desired, observed: o.StateProject, repository: repo}
}
