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

package aws

import (
	"strings"

	projectpkg "lvx-deploy/internal/project"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/state"
)

// ProjectResources lists project-level AWS resources recorded in lvx-state.yaml.
// These are independent of network deploy status.
type ProjectResources struct {
	StorageBucket        string
	AccountID            string
	BootstrapStackName   string
	ProjectCloudActive   bool
	DockerHubSecretARN   string
	HuggingFaceSecretARN string
}

// ProjectResourcesFromState extracts known project storage and credential handles from state.
func ProjectResourcesFromState(sp state.Project) ProjectResources {
	if sp.Provider.AWS == nil {
		return ProjectResources{}
	}
	aws := sp.Provider.AWS
	stackName := strings.TrimSpace(aws.BootstrapStackName)
	return ProjectResources{
		StorageBucket:        strings.TrimSpace(aws.Storage.BucketName),
		AccountID:            strings.TrimSpace(aws.AccountID),
		BootstrapStackName:   stackName,
		DockerHubSecretARN:   strings.TrimSpace(aws.Secrets.DockerHub.CredentialsSecretARN),
		HuggingFaceSecretARN: strings.TrimSpace(aws.Secrets.HuggingFace.CredentialsSecretARN),
	}
}

// ProjectResourcesFromMergedState extracts project resources and cloud-active status.
func ProjectResourcesFromMergedState(merged types.Project, sp state.Project) ProjectResources {
	resources := ProjectResourcesFromState(sp)
	resources.ProjectCloudActive = projectpkg.CloudResourcesActive(merged, sp)
	return resources
}

func resourceIDMatchesKnown(resourceID, known string) bool {
	resourceID = strings.TrimSpace(resourceID)
	known = strings.TrimSpace(known)
	return resourceID != "" && known != "" && resourceID == known
}
