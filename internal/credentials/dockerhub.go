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

package credentials

import (
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

// AddOutcome describes the result of adding credentials to the plan.
type AddOutcome int

const (
	AddOutcomeCreated AddOutcome = iota
	AddOutcomeAlreadyConfigured
)

// AddResult summarizes an add operation.
type AddResult struct {
	Outcome AddOutcome
}

// EditBlockReason reports why an edit cannot proceed.
type EditBlockReason int

const (
	EditOK EditBlockReason = iota
	EditNotConfigured
	EditPlannedDelete
)

// EditResult summarizes an edit operation.
type EditResult struct {
	Changed     bool
	BlockReason EditBlockReason
}

// DeleteOutcome describes the result of removing credentials from the plan.
type DeleteOutcome int

const (
	DeleteOutcomeNotConfigured DeleteOutcome = iota
	DeleteOutcomeAlreadyPlanned
	DeleteOutcomePlannedDelete
	DeleteOutcomeRemovedFromPlan
)

// DeleteResult summarizes a delete operation.
type DeleteResult struct {
	Outcome DeleteOutcome
}

// AddDockerHub configures Docker Hub credentials in the plan.
func AddDockerHub(planProj plan.Project, username string) (plan.Project, AddResult) {
	if planProj.Credentials.DockerHub.Configured() && planProj.Credentials.DockerHub.OnDeploy != common.ActionDelete {
		return planProj, AddResult{Outcome: AddOutcomeAlreadyConfigured}
	}
	planProj.Credentials.DockerHub = plan.DockerHubCredentials{
		OnDeploy: common.ActionCreate,
		Username: username,
	}
	return planProj, AddResult{Outcome: AddOutcomeCreated}
}

// EditDockerHub updates Docker Hub username in the plan.
func EditDockerHub(planProj plan.Project, username string) (plan.Project, EditResult) {
	if !planProj.Credentials.DockerHub.Configured() {
		return planProj, EditResult{BlockReason: EditNotConfigured}
	}
	if planProj.Credentials.DockerHub.OnDeploy == common.ActionDelete {
		return planProj, EditResult{BlockReason: EditPlannedDelete}
	}
	planProj.Credentials.DockerHub.Username = username
	planProj.Credentials.DockerHub.OnDeploy = common.ActionUpdate
	return planProj, EditResult{Changed: true}
}

// DeleteDockerHub removes or marks Docker Hub credentials for deletion.
func DeleteDockerHub(planProj plan.Project, stateProj state.Project) (plan.Project, DeleteResult) {
	if !planProj.Credentials.DockerHub.Configured() {
		return planProj, DeleteResult{Outcome: DeleteOutcomeNotConfigured}
	}
	if planProj.Credentials.DockerHub.OnDeploy == common.ActionDelete {
		return planProj, DeleteResult{Outcome: DeleteOutcomeAlreadyPlanned}
	}

	secretARN := DockerHubSecretARN(stateProj)
	if secretARN != "" {
		planProj.Credentials.DockerHub.OnDeploy = common.ActionDelete
		return planProj, DeleteResult{Outcome: DeleteOutcomePlannedDelete}
	}
	planProj.Credentials.DockerHub = plan.EmptyDockerHubCredentials()
	return planProj, DeleteResult{Outcome: DeleteOutcomeRemovedFromPlan}
}

// RestoreDockerHub clears on_deploy DELETE on Docker Hub credentials.
func RestoreDockerHub(planProj plan.Project) (plan.Project, bool) {
	if !planProj.Credentials.DockerHub.Configured() {
		return planProj, false
	}
	if planProj.Credentials.DockerHub.OnDeploy != common.ActionDelete {
		return planProj, false
	}
	planProj.Credentials.DockerHub.OnDeploy = ""
	return planProj, true
}
