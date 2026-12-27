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
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

// deploymentWorkspace owns session inputs. Orchestrator.StateProject points to
// the same observed state; transitions update that owner before persistence.
type deploymentWorkspace struct {
	desired    plan.Project
	observed   *state.Project
	repository repository.Repository
}

func (o *Orchestrator) setDesiredServiceAction(id string, action common.Action) {
	if o.workspace == nil {
		return
	}
	for i := range o.workspace.desired.Services {
		if o.workspace.desired.Services[i].ID == id {
			o.workspace.desired.Services[i].OnDeploy = action
			return
		}
	}
}
func (o *Orchestrator) setDesiredEndpointAction(id string, action common.Action) {
	if o.workspace == nil {
		return
	}
	for i := range o.workspace.desired.Endpoints {
		if o.workspace.desired.Endpoints[i].ID == id {
			o.workspace.desired.Endpoints[i].OnDeploy = action
			return
		}
	}
}
func (o *Orchestrator) setDesiredKeyAction(id string, action common.Action) {
	if o.workspace == nil {
		return
	}
	for i := range o.workspace.desired.Keys {
		if o.workspace.desired.Keys[i].ID == id {
			o.workspace.desired.Keys[i].OnDeploy = action
			return
		}
	}
}

// recordDesiredNetwork captures a completed network intent transition.
func (o *Orchestrator) recordDesiredNetwork() {
	if o.workspace != nil && o.Project != nil {
		o.workspace.desired.Network = repository.NetworkToPlanNetwork(o.Project.Network)
	}
}
