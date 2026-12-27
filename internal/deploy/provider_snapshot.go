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
	"lvx-deploy/internal/deploy/deployment"
	"slices"

	"lvx-deploy/internal/types/state"
)

func cloneObservedProvider(provider state.ProjectProvider) state.ProjectProvider {
	if provider.AWS == nil {
		return provider
	}
	aws := *provider.AWS
	aws.OperatorRoleARNs = slices.Clone(aws.OperatorRoleARNs)
	aws.Secrets.DockerHub.Meta.UpdatedAt = copyValue(aws.Secrets.DockerHub.Meta.UpdatedAt)
	aws.Secrets.HuggingFace.Meta.UpdatedAt = copyValue(aws.Secrets.HuggingFace.Meta.UpdatedAt)
	aws.Storage.Meta.UpdatedAt = copyValue(aws.Storage.Meta.UpdatedAt)
	aws.Storage.DeployJournal = cloneDeployJournal(aws.Storage.DeployJournal)
	aws.TempEC2Workers.ModelStaging = deployment.CloneStagingQueue(aws.TempEC2Workers.ModelStaging)
	provider.AWS = &aws
	return provider
}
