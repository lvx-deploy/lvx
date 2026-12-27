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
	"lvx-deploy/internal/clioutput"
	credentialspkg "lvx-deploy/internal/credentials"
	"lvx-deploy/internal/planpreview"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

type credentialProvider struct {
	infoNotConfigured        string
	infoAlreadyPlannedDelete string
	confirmPrompt            string
	okDeleted                string
	okRestored               string
	restoreComponentLabel    string
	tokenEnv                 string

	configured    func(plan.Credentials) bool
	deployed      func(state.Project) bool
	plannedDelete func(plan.Credentials) bool
	deleteEntry   func(plan.Credentials) any
	delete        func(plan.Project, state.Project) plan.Project
	restore       func(plan.Project) (plan.Project, bool)
}

var dockerHubCredential = credentialProvider{
	infoNotConfigured:        clioutput.InfoCredentialDockerHubNotConfigured,
	infoAlreadyPlannedDelete: clioutput.InfoCredentialDockerHubAlreadyPlannedDelete,
	confirmPrompt:            "Are you sure you want to remove Docker Hub auth credentials from the plan?",
	okDeleted:                clioutput.OKCredentialDockerHubDeleted,
	okRestored:               clioutput.OKCredentialDockerHubRestored,
	restoreComponentLabel:    "Docker Hub credential",
	tokenEnv:                 plan.EnvVarDockerHubToken,
	configured: func(c plan.Credentials) bool {
		return c.DockerHub.Configured()
	},
	deployed: func(s state.Project) bool {
		return credentialspkg.DockerHubSecretARN(s) != ""
	},
	plannedDelete: func(c plan.Credentials) bool {
		return c.DockerHub.OnDeploy == common.ActionDelete
	},
	deleteEntry: func(c plan.Credentials) any {
		return planpreview.CredentialsDockerHubEntry(c.DockerHub)
	},
	delete: func(planProj plan.Project, stateProj state.Project) plan.Project {
		planProj, _ = credentialspkg.DeleteDockerHub(planProj, stateProj)
		return planProj
	},
	restore: func(planProj plan.Project) (plan.Project, bool) {
		return credentialspkg.RestoreDockerHub(planProj)
	},
}

var huggingFaceCredential = credentialProvider{
	infoNotConfigured:        clioutput.InfoCredentialHuggingFaceNotConfigured,
	infoAlreadyPlannedDelete: clioutput.InfoCredentialHuggingFaceAlreadyPlannedDelete,
	confirmPrompt:            "Are you sure you want to remove Hugging Face auth credentials from the plan?",
	okDeleted:                clioutput.OKCredentialHuggingFaceDeleted,
	okRestored:               clioutput.OKCredentialHuggingFaceRestored,
	restoreComponentLabel:    "Hugging Face credential",
	tokenEnv:                 plan.EnvVarHuggingFaceToken,
	configured: func(c plan.Credentials) bool {
		return c.HuggingFace.Configured()
	},
	deployed: func(s state.Project) bool {
		return credentialspkg.HuggingFaceSecretARN(s) != ""
	},
	plannedDelete: func(c plan.Credentials) bool {
		return c.HuggingFace.OnDeploy == common.ActionDelete
	},
	deleteEntry: func(c plan.Credentials) any {
		return planpreview.CredentialsHuggingFaceEntry(c.HuggingFace)
	},
	delete: func(planProj plan.Project, stateProj state.Project) plan.Project {
		planProj, _ = credentialspkg.DeleteHuggingFace(planProj, stateProj)
		return planProj
	},
	restore: func(planProj plan.Project) (plan.Project, bool) {
		return credentialspkg.RestoreHuggingFace(planProj)
	},
}
