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

// RefreshOutcome describes the result of planning a credential token refresh.
type RefreshOutcome int

const (
	RefreshOutcomePlanned RefreshOutcome = iota
	RefreshOutcomeAlreadyPlanned
	RefreshOutcomePendingCreate
	RefreshOutcomeNotConfigured
	RefreshOutcomePlannedDelete
)

// RefreshResult summarizes a token refresh plan change.
type RefreshResult struct {
	Outcome RefreshOutcome
}

// RefreshDockerHub plans a Docker Hub token rewrite on the next deploy.
// The username is left unchanged. The token is read from the environment at deploy time.
func RefreshDockerHub(planProj plan.Project, stateProj state.Project) (plan.Project, RefreshResult) {
	cred := planProj.Credentials.DockerHub
	if !cred.Configured() {
		return planProj, RefreshResult{Outcome: RefreshOutcomeNotConfigured}
	}
	switch cred.OnDeploy {
	case common.ActionDelete:
		return planProj, RefreshResult{Outcome: RefreshOutcomePlannedDelete}
	case common.ActionUpdate:
		return planProj, RefreshResult{Outcome: RefreshOutcomeAlreadyPlanned}
	case common.ActionCreate:
		if DockerHubSecretARN(stateProj) == "" {
			return planProj, RefreshResult{Outcome: RefreshOutcomePendingCreate}
		}
	}

	if DockerHubSecretARN(stateProj) == "" {
		planProj.Credentials.DockerHub.OnDeploy = common.ActionCreate
		return planProj, RefreshResult{Outcome: RefreshOutcomePlanned}
	}
	planProj.Credentials.DockerHub.OnDeploy = common.ActionUpdate
	return planProj, RefreshResult{Outcome: RefreshOutcomePlanned}
}

// RefreshHuggingFace plans a Hugging Face token rewrite on the next deploy.
// The token is read from the environment at deploy time.
func RefreshHuggingFace(planProj plan.Project, stateProj state.Project) (plan.Project, RefreshResult) {
	cred := planProj.Credentials.HuggingFace
	arn := HuggingFaceSecretARN(stateProj)
	if cred.OnDeploy == common.ActionDelete {
		return planProj, RefreshResult{Outcome: RefreshOutcomePlannedDelete}
	}
	if !cred.Configured() && arn == "" {
		return planProj, RefreshResult{Outcome: RefreshOutcomeNotConfigured}
	}
	switch cred.OnDeploy {
	case common.ActionUpdate:
		return planProj, RefreshResult{Outcome: RefreshOutcomeAlreadyPlanned}
	case common.ActionCreate:
		if arn == "" {
			return planProj, RefreshResult{Outcome: RefreshOutcomePendingCreate}
		}
	}

	planProj.Credentials.HuggingFace.Enabled = true
	planProj.Credentials.HuggingFace.OnDeploy = common.ActionUpdate
	return planProj, RefreshResult{Outcome: RefreshOutcomePlanned}
}
