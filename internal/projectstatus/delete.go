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
	"fmt"

	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/state"
)

// DeleteBlocker describes ephemeral work that must settle before project cascade delete or deploy teardown.
type DeleteBlocker struct {
	Reason string
}

// DeleteBlockers reports staging/build workers and DEPLOYING services that block project teardown.
func DeleteBlockers(project types.Project, stateProj state.Project) []DeleteBlocker {
	var blockers []DeleteBlocker

	if aws := stateProj.Provider.AWS; aws != nil && aws.TempEC2Workers.HasActiveStagingWorkers() {
		blockers = append(blockers, DeleteBlocker{
			Reason: "model staging or image build workers are still running",
		})
	}
	if state.HasActiveImageBuildWorkers(stateProj.Images) {
		blockers = append(blockers, DeleteBlocker{
			Reason: "image build workers are still running",
		})
	}
	for _, srv := range project.Services {
		if srv.State.Status != state.ServiceStatusDeploying {
			continue
		}
		label := srv.Plan.Name
		if label == "" {
			label = srv.ID
		}
		blockers = append(blockers, DeleteBlocker{
			Reason: fmt.Sprintf("service %s is still starting (DEPLOYING)", label),
		})
	}
	return blockers
}
