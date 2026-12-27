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

package statejournal

import (
	"strings"

	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/state"
)

// NormalizeProject compacts eligible deploy journals and trims settled staging
// overlays before persisting or after reading lvx-state.yaml.
func NormalizeProject(sp *state.Project) {
	if sp == nil {
		return
	}
	compactProjectJournals(sp)
	trimReadyStagingArtifacts(sp)
	trimStagingQueues(sp)
	trimEmptyComponentMeta(sp)
	trimUnconfiguredSecrets(sp)
	trimUnconfiguredWorkerInfra(sp)
}

func compactProjectJournals(sp *state.Project) {
	if sp.Network.Deployed() && sp.Network.AWS != nil {
		status := string(sp.Network.Status)
		if sp.Network.AWS.DeployJournal != nil {
			sp.Network.AWS.DeployJournal = compactIfEligible(sp.Network.AWS.DeployJournal, status)
		}
	}
	if sp.Provider.AWS != nil && sp.Provider.AWS.Storage.DeployJournal != nil {
		sp.Provider.AWS.Storage.DeployJournal = compactIfEligible(sp.Provider.AWS.Storage.DeployJournal, "")
	}
	for i := range sp.Services {
		if sp.Services[i].AWS == nil {
			continue
		}
		sp.Services[i].AWS.DeployJournal = compactIfEligible(
			sp.Services[i].AWS.DeployJournal,
			string(sp.Services[i].Status),
		)
	}
	for i := range sp.Endpoints {
		if sp.Endpoints[i].AWS == nil {
			continue
		}
		sp.Endpoints[i].AWS.DeployJournal = compactIfEligible(
			sp.Endpoints[i].AWS.DeployJournal,
			string(sp.Endpoints[i].Status),
		)
	}
	for i := range sp.Keys {
		if sp.Keys[i].AWS == nil {
			continue
		}
		sp.Keys[i].AWS.DeployJournal = compactIfEligible(
			sp.Keys[i].AWS.DeployJournal,
			string(sp.Keys[i].Status),
		)
	}
	for i := range sp.Models {
		if sp.Models[i].AWS == nil {
			continue
		}
		sp.Models[i].AWS.DeployJournal = compactIfEligible(sp.Models[i].AWS.DeployJournal, string(sp.Models[i].Status))
	}
	for i := range sp.Images {
		if sp.Images[i].AWS == nil {
			continue
		}
		sp.Images[i].AWS.DeployJournal = compactIfEligible(sp.Images[i].AWS.DeployJournal, string(sp.Images[i].Status))
	}
}

func trimReadyStagingArtifacts(sp *state.Project) {
	for i := range sp.Models {
		trimModelStagingReady(&sp.Models[i])
	}
	for i := range sp.Images {
		trimImageBuildReady(&sp.Images[i])
	}
}

func trimModelStagingReady(m *state.Model) {
	if m == nil || m.Status != state.ModelStatusReady {
		return
	}
	m.Staging.Progress = common.StagingProgress{}
	m.Staging.TaskID = ""
	m.Staging.QueueURI = ""
	m.Staging.StartedAt = nil
	m.Staging.UpdatedAt = nil
	m.Staging.Error = nil
	m.Staging.Destination.ProgressKey = ""
	if m.Staging.Status == "" {
		m.Staging.Status = common.StagingTaskStatusSucceeded
	}
	if m.Staging.Phase == "" {
		m.Staging.Phase = common.StagingPhaseCompleted
	}
}

func trimImageBuildReady(img *state.Image) {
	if img == nil || img.Status != state.ImageStatusReady {
		return
	}
	img.Build.Progress = common.StagingProgress{}
	img.Build.TaskID = ""
	img.Build.Worker = nil
	img.Build.StartedAt = nil
	img.Build.UpdatedAt = nil
	img.Build.Error = nil
	if img.Build.Status == "" {
		img.Build.Status = common.StagingTaskStatusSucceeded
	}
	if img.Build.Phase == "" {
		img.Build.Phase = common.StagingPhaseCompleted
	}
}

func trimStagingQueues(sp *state.Project) {
	if sp.Provider.AWS == nil {
		return
	}
	queue := sp.Provider.AWS.TempEC2Workers.ModelStaging
	sp.Provider.AWS.TempEC2Workers.ModelStaging = state.TrimStagingQueueForState(&queue)
	if sp.Provider.AWS.TempEC2Workers.Idle() {
		sp.Provider.AWS.TempEC2Workers = state.StagingWorkers{}
	}
}

func trimEmptyComponentMeta(sp *state.Project) {
	for i := range sp.Models {
		clearComponentMetaIfEmpty(&sp.Models[i].Meta)
	}
	for i := range sp.Images {
		clearComponentMetaIfEmpty(&sp.Images[i].Meta)
	}
	for i := range sp.Services {
		clearComponentMetaIfEmpty(&sp.Services[i].Meta)
	}
	for i := range sp.Endpoints {
		clearComponentMetaIfEmpty(&sp.Endpoints[i].Meta)
	}
	for i := range sp.Keys {
		clearComponentMetaIfEmpty(&sp.Keys[i].Meta)
	}
	if sp.Provider.AWS != nil {
		aws := sp.Provider.AWS
		clearComponentMetaIfEmpty(&aws.Storage.Meta)
		clearComponentMetaIfEmpty(&aws.Secrets.DockerHub.Meta)
		clearComponentMetaIfEmpty(&aws.Secrets.HuggingFace.Meta)
	}
}

func clearComponentMetaIfEmpty(meta *common.ComponentMeta) {
	if meta != nil && state.ComponentMetaEmpty(*meta) {
		*meta = common.ComponentMeta{}
	}
}

func trimUnconfiguredSecrets(sp *state.Project) {
	if sp.Provider.AWS == nil {
		return
	}
	secrets := &sp.Provider.AWS.Secrets
	if strings.TrimSpace(secrets.DockerHub.CredentialsSecretARN) == "" {
		secrets.DockerHub = state.DockerHubSecret{}
	}
	if strings.TrimSpace(secrets.HuggingFace.CredentialsSecretARN) == "" {
		secrets.HuggingFace = state.HuggingFaceSecret{}
	}
}

func trimUnconfiguredWorkerInfra(sp *state.Project) {
	if sp.Provider.AWS == nil {
		return
	}
	aws := sp.Provider.AWS
	if !aws.ModelWorkerInfra.Configured() {
		aws.ModelWorkerInfra = state.WorkerInfra{}
	}
	if !aws.ImageBuildWorkerInfra.Configured() {
		aws.ImageBuildWorkerInfra = state.WorkerInfra{}
	}
}
