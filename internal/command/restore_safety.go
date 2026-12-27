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

package command

import (
	"fmt"

	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/state"
)

// validateComponentRestore keeps restore as a pre-apply plan operation. Once a
// delete has started, deploy must finish or retry the journaled cleanup before
// the component can be added again. It also prevents restoring a dependent
// while its parent is still planned for deletion.
func validateComponentRestore(project types.Project, kind common.ComponentKind, id string) error {
	if componentDeleteStarted(project, kind, id) {
		return fmt.Errorf(
			"cannot restore %s %s: deletion has already started; run `lvx deploy` to resume cleanup",
			kind,
			id,
		)
	}

	parentKind, parentID, parentName, blocked := deletingParent(project, kind, id)
	if !blocked {
		return nil
	}
	return fmt.Errorf(
		"cannot restore %s %s: %s %s is planned for deletion; restore the %s first",
		kind,
		id,
		parentKind,
		componentRefLabel(parentID, parentName),
		parentKind,
	)
}

func componentDeleteStarted(project types.Project, kind common.ComponentKind, id string) bool {
	switch kind {
	case common.ComponentKindModel:
		for _, model := range project.Assets.StateModels {
			if model.ID != id {
				continue
			}
			return model.Status == state.ModelStatusDeleting || deleteJournalStarted(modelJournal(model))
		}
	case common.ComponentKindImage:
		for _, image := range project.Assets.StateImages {
			if image.ID != id {
				continue
			}
			return image.Status == state.ImageStatusDeleting || deleteJournalStarted(imageJournal(image))
		}
	case common.ComponentKindService:
		for _, service := range project.Services {
			if service.ID != id {
				continue
			}
			return service.State.Status == state.ServiceStatusDeleting || deleteJournalStarted(service.State.DeployJournal)
		}
	case common.ComponentKindEndpoint:
		for _, endpoint := range project.Endpoints {
			if endpoint.ID != id {
				continue
			}
			return endpoint.State.Status == state.EndpointStatusDeleting || deleteJournalStarted(endpointJournal(endpoint.State))
		}
	case common.ComponentKindKey:
		for _, key := range project.Keys {
			if key.ID != id {
				continue
			}
			return deleteJournalStarted(keyJournal(key.State))
		}
	}
	return false
}

func deleteJournalStarted(journal *state.AWSDeployJournal) bool {
	return journal != nil && journal.Operation == state.OperationDelete
}

func modelJournal(model state.Model) *state.AWSDeployJournal {
	if model.AWS == nil {
		return nil
	}
	return model.AWS.DeployJournal
}

func imageJournal(image state.Image) *state.AWSDeployJournal {
	if image.AWS == nil {
		return nil
	}
	return image.AWS.DeployJournal
}

func endpointJournal(endpoint state.Endpoint) *state.AWSDeployJournal {
	if endpoint.AWS == nil {
		return nil
	}
	return endpoint.AWS.DeployJournal
}

func keyJournal(key state.Key) *state.AWSDeployJournal {
	if key.AWS == nil {
		return nil
	}
	return key.AWS.DeployJournal
}

// deletingParent returns the immediate parent of a dependent when that parent
// is still planned for deletion. Models and images have no parent in this
// command graph; a baked image is self-contained after model acquisition.
func deletingParent(project types.Project, kind common.ComponentKind, id string) (common.ComponentKind, string, string, bool) {
	switch kind {
	case common.ComponentKindService:
		for _, service := range project.Services {
			if service.ID != id {
				continue
			}
			for _, image := range project.Assets.Images {
				if image.ID == service.Plan.ImageID && image.OnDeploy == common.ActionDelete {
					return common.ComponentKindImage, image.ID, image.Name, true
				}
			}
		}
	case common.ComponentKindEndpoint:
		for _, endpoint := range project.Endpoints {
			if endpoint.ID != id {
				continue
			}
			for _, service := range project.Services {
				if service.ID == endpoint.Plan.ServiceID && service.OnDeploy == common.ActionDelete {
					return common.ComponentKindService, service.ID, service.Plan.Name, true
				}
			}
		}
	case common.ComponentKindKey:
		for _, key := range project.Keys {
			if key.ID != id {
				continue
			}
			for _, endpoint := range project.Endpoints {
				if endpoint.ID == key.Plan.EndpointID && endpoint.OnDeploy == common.ActionDelete {
					return common.ComponentKindEndpoint, endpoint.ID, endpoint.Plan.Name, true
				}
			}
		}
	}
	return "", "", "", false
}
