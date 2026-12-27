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

package project

import (
	"fmt"
	"strings"

	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
	plantypes "lvx-deploy/internal/types/plan"
)

// CascadePlannedComponent records one component planned during project cascade delete.
type CascadePlannedComponent struct {
	Kind        common.ComponentKind
	ID          string
	Name        string
	Removed     bool
	BeforeEntry any
}

// PlanCascadeDeletes plans every deployed component for deletion, then the project root.
func PlanCascadeDeletes(project *types.Project) []CascadePlannedComponent {
	if project == nil {
		return nil
	}

	blockers := LiveComponents(*project)
	planned := make([]CascadePlannedComponent, 0, len(blockers)+1)
	for _, blocker := range blockers {
		beforeEntry := cascadePlanEntryBefore(project, blocker)
		removed := markLiveComponentForDeletion(project, blocker)
		planned = append(planned, CascadePlannedComponent{
			Kind:        blocker.Kind,
			ID:          blocker.ID,
			Name:        blocker.Name,
			Removed:     removed,
			BeforeEntry: beforeEntry,
		})
	}

	planned = append(planned, resolvePendingPlanComponents(project)...)

	beforeProject := cascadeProjectShellBefore(project)
	project.OnDeploy = common.ActionDelete
	planned = append(planned, CascadePlannedComponent{
		Kind:        common.ComponentKindProject,
		ID:          project.ID,
		Name:        project.Name,
		BeforeEntry: beforeProject,
	})

	return planned
}

func markLiveComponentForDeletion(project *types.Project, c LiveComponent) bool {
	switch c.Kind {
	case common.ComponentKindNetwork:
		if c.ID == networkEdgeRef {
			markNetworkEdgeForDeletion(project)
			return false
		}
		if c.ID == networkFoundationRef {
			markNetworkFoundationForDeletion(project)
			return false
		}
	case common.ComponentKindCredentials:
		markCredentialForDeletion(project, c.ID)
		return false
	default:
		return markPlanComponentForDeletion(project, c.Kind, c.ID)
	}
	return false
}

func markPlanComponentForDeletion(project *types.Project, kind common.ComponentKind, id string) bool {
	switch kind {
	case common.ComponentKindModel:
		for i := range project.Assets.Models {
			if project.Assets.Models[i].ID != id {
				continue
			}
			if !modelDeployed(project.Assets.StateModels, id) {
				project.Assets.Models = removeModelByID(project.Assets.Models, id)
				return true
			}
			project.Assets.Models[i].OnDeploy = common.ActionDelete
			return false
		}
	case common.ComponentKindImage:
		for i := range project.Assets.Images {
			if project.Assets.Images[i].ID != id {
				continue
			}
			if !imageDeployed(project.Assets.StateImages, id) {
				project.Assets.Images = removeImageByID(project.Assets.Images, id)
				return true
			}
			project.Assets.Images[i].OnDeploy = common.ActionDelete
			return false
		}
	case common.ComponentKindService:
		for i := range project.Services {
			if project.Services[i].ID != id {
				continue
			}
			if !serviceDeployed(project.Services, id) {
				project.Services = removeServiceByID(project.Services, id)
				return true
			}
			project.Services[i].OnDeploy = common.ActionDelete
			return false
		}
	case common.ComponentKindEndpoint:
		for i := range project.Endpoints {
			if project.Endpoints[i].ID != id {
				continue
			}
			if !endpointDeployed(project.Endpoints, id) {
				project.Endpoints = removeEndpointByID(project.Endpoints, id)
				return true
			}
			project.Endpoints[i].OnDeploy = common.ActionDelete
			return false
		}
	case common.ComponentKindKey:
		for i := range project.Keys {
			if project.Keys[i].ID != id {
				continue
			}
			if !keyDeployed(project.Keys, id) {
				project.Keys = removeKeyByID(project.Keys, id)
				return true
			}
			project.Keys[i].OnDeploy = common.ActionDelete
			return false
		}
	}
	return false
}

func markNetworkEdgeForDeletion(project *types.Project) {
	if project.Network == nil || !types.NetworkEdgeComplete(project.Network) {
		clearUndeployedNetworkEdge(project)
		return
	}
	net := project.Network
	if !net.Plan.Edge.Enabled {
		net.Plan.Edge.OnDeploy = ""
		return
	}
	net.Plan.Edge.OnDeploy = common.ActionDelete
}

func markNetworkFoundationForDeletion(project *types.Project) {
	if project.Network == nil {
		return
	}
	net := project.Network
	if networkFoundationHasCloudResources(net) {
		net.Plan.Foundation.OnDeploy = common.ActionDelete
		markNetworkEdgeForDeletionIfEnabled(net)
		return
	}
	clearUndeployedNetwork(project)
}

func markNetworkEdgeForDeletionIfEnabled(net *types.Network) {
	if net == nil || !net.Plan.Edge.Enabled {
		if net != nil {
			net.Plan.Edge.OnDeploy = ""
		}
		return
	}
	net.Plan.Edge.OnDeploy = common.ActionDelete
}

func clearUndeployedNetworkEdge(project *types.Project) {
	if project.Network == nil {
		return
	}
	project.Network.Plan.Edge.Enabled = false
	project.Network.Plan.Edge.OnDeploy = ""
}

func clearUndeployedNetwork(project *types.Project) {
	if project.Network == nil {
		return
	}
	project.Network.Plan.Foundation.Enabled = false
	project.Network.Plan.Foundation.OnDeploy = ""
	clearUndeployedNetworkEdge(project)
}

func markCredentialForDeletion(project *types.Project, id string) {
	aws := project.StateProvider.AWS
	switch id {
	case credentialDockerHubID:
		if aws != nil && aws.Secrets.DockerHub.CredentialsSecretARN != "" {
			project.Credentials.DockerHub.OnDeploy = common.ActionDelete
			return
		}
		project.Credentials.DockerHub = plantypes.EmptyDockerHubCredentials()
	case credentialHuggingFaceID:
		if aws != nil && aws.Secrets.HuggingFace.CredentialsSecretARN != "" {
			project.Credentials.HuggingFace.OnDeploy = common.ActionDelete
			return
		}
		project.Credentials.HuggingFace = plantypes.EmptyHuggingFaceCredentials()
	}
}

func removeModelByID(models []plantypes.Model, id string) []plantypes.Model {
	out := models[:0]
	for _, m := range models {
		if m.ID != id {
			out = append(out, m)
		}
	}
	return out
}

func removeImageByID(images []plantypes.Image, id string) []plantypes.Image {
	out := images[:0]
	for _, img := range images {
		if img.ID != id {
			out = append(out, img)
		}
	}
	return out
}

func removeServiceByID(services []types.Service, id string) []types.Service {
	out := services[:0]
	for _, s := range services {
		if s.ID != id {
			out = append(out, s)
		}
	}
	return out
}

func removeEndpointByID(endpoints []types.Endpoint, id string) []types.Endpoint {
	out := endpoints[:0]
	for _, e := range endpoints {
		if e.ID != id {
			out = append(out, e)
		}
	}
	return out
}

func removeKeyByID(keys []types.Key, id string) []types.Key {
	out := keys[:0]
	for _, k := range keys {
		if k.ID != id {
			out = append(out, k)
		}
	}
	return out
}

// FormatShellDeleteConfirmPrompt builds the confirmation prompt for shell-only project delete.
func FormatShellDeleteConfirmPrompt(projectName, projectID string, pendingOnly []LiveComponent) string {
	base := fmt.Sprintf(
		"Are you sure you want to plan project %s (%s) for deletion?",
		projectName,
		projectID,
	)
	if note := formatPendingOnlyRemovalNote(pendingOnly); note != "" {
		return base + " " + note
	}
	return base
}

// FormatCascadeConfirmPrompt builds the confirmation prompt for project cascade delete.
func FormatCascadeConfirmPrompt(projectName, projectID string, deployedCount int, pendingOnly []LiveComponent) string {
	pendingNote := formatPendingOnlyRemovalNote(pendingOnly)

	if deployedCount <= 0 {
		base := fmt.Sprintf(
			"Are you sure you want to plan project %s (%s) for deletion?",
			projectName,
			projectID,
		)
		if pendingNote != "" {
			return base + " " + pendingNote
		}
		return base
	}

	totalCount := deployedCount + 1
	base := fmt.Sprintf(
		"Plan %d components for deletion (including project %s (%s) and all deployed resources)?",
		totalCount,
		projectName,
		projectID,
	)
	if pendingNote != "" {
		return base + " " + pendingNote
	}
	return base
}

func formatPendingOnlyRemovalNote(pendingOnly []LiveComponent) string {
	if len(pendingOnly) == 0 {
		return ""
	}
	labels := make([]string, len(pendingOnly))
	for i, c := range pendingOnly {
		labels[i] = liveComponentLabel(c)
	}
	return fmt.Sprintf(
		"Planned components not yet deployed will also be removed from the plan: %s.",
		strings.Join(labels, ", "),
	)
}
