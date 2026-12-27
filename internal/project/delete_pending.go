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
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
)

func hasPendingDeployIntent(action common.Action) bool {
	return action == common.ActionCreate || action == common.ActionUpdate
}

// PendingOnlyComponents returns plan components with CREATE/UPDATE intent that have
// not been deployed yet (no cloud resources to tear down).
func PendingOnlyComponents(project types.Project) []LiveComponent {
	var pending []LiveComponent
	appendPendingKeyComponents(project, &pending)
	appendPendingEndpointComponents(project, &pending)
	appendPendingServiceComponents(project, &pending)
	appendPendingNetworkComponents(project, &pending)
	appendPendingImageComponents(project, &pending)
	appendPendingModelComponents(project, &pending)
	appendPendingCredentialComponents(project, &pending)
	sortLiveComponents(pending)
	return pending
}

// PlanShellForDeletion plans project root DELETE and drops pending plan-only components.
func PlanShellForDeletion(project *types.Project) []CascadePlannedComponent {
	if project == nil {
		return nil
	}
	planned := resolvePendingPlanComponents(project)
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

// resolvePendingPlanComponents removes undeployed CREATE/UPDATE components from the plan.
// Deployed components with pending intent are marked DELETE.
func resolvePendingPlanComponents(project *types.Project) []CascadePlannedComponent {
	if project == nil {
		return nil
	}

	var planned []CascadePlannedComponent
	for _, c := range PendingOnlyComponents(*project) {
		beforeEntry := cascadePlanEntryBefore(project, c)
		removed := markPendingComponentForDeletion(project, c)
		planned = append(planned, CascadePlannedComponent{
			Kind:        c.Kind,
			ID:          c.ID,
			Name:        c.Name,
			Removed:     removed,
			BeforeEntry: beforeEntry,
		})
	}
	return planned
}

func markPendingComponentForDeletion(project *types.Project, c LiveComponent) bool {
	switch c.Kind {
	case common.ComponentKindNetwork:
		if c.ID == networkEdgeRef {
			clearUndeployedNetworkEdge(project)
			return true
		}
		if c.ID == networkFoundationRef {
			clearUndeployedNetwork(project)
			return true
		}
	case common.ComponentKindCredentials:
		markCredentialForDeletion(project, c.ID)
		return true
	default:
		return markPlanComponentForDeletion(project, c.Kind, c.ID)
	}
	return false
}

func appendPendingModelComponents(project types.Project, pending *[]LiveComponent) {
	for _, mdl := range project.Assets.Models {
		if !hasPendingDeployIntent(mdl.OnDeploy) || modelDeployed(project.Assets.StateModels, mdl.ID) {
			continue
		}
		*pending = append(*pending, LiveComponent{
			Kind: common.ComponentKindModel,
			ID:   mdl.ID,
			Name: mdl.Name,
		})
	}
}

func appendPendingImageComponents(project types.Project, pending *[]LiveComponent) {
	for _, img := range project.Assets.Images {
		if !hasPendingDeployIntent(img.OnDeploy) || imageDeployed(project.Assets.StateImages, img.ID) {
			continue
		}
		*pending = append(*pending, LiveComponent{
			Kind: common.ComponentKindImage,
			ID:   img.ID,
			Name: img.Name,
		})
	}
}

func appendPendingServiceComponents(project types.Project, pending *[]LiveComponent) {
	for _, srv := range project.Services {
		if !hasPendingDeployIntent(srv.OnDeploy) || serviceDeployed(project.Services, srv.ID) {
			continue
		}
		*pending = append(*pending, LiveComponent{
			Kind: common.ComponentKindService,
			ID:   srv.ID,
			Name: srv.Plan.Name,
		})
	}
}

func appendPendingEndpointComponents(project types.Project, pending *[]LiveComponent) {
	for _, ep := range project.Endpoints {
		if !hasPendingDeployIntent(ep.OnDeploy) || endpointDeployed(project.Endpoints, ep.ID) {
			continue
		}
		*pending = append(*pending, LiveComponent{
			Kind: common.ComponentKindEndpoint,
			ID:   ep.ID,
			Name: ep.Plan.Name,
		})
	}
}

func appendPendingKeyComponents(project types.Project, pending *[]LiveComponent) {
	for _, key := range project.Keys {
		if !hasPendingDeployIntent(key.OnDeploy) || keyDeployed(project.Keys, key.ID) {
			continue
		}
		*pending = append(*pending, LiveComponent{
			Kind: common.ComponentKindKey,
			ID:   key.ID,
			Name: key.Plan.Name,
		})
	}
}

func appendPendingNetworkComponents(project types.Project, pending *[]LiveComponent) {
	if project.Network == nil {
		return
	}
	net := project.Network
	if hasPendingDeployIntent(net.Plan.Edge.OnDeploy) && !types.NetworkEdgeComplete(net) {
		*pending = append(*pending, LiveComponent{
			Kind: common.ComponentKindNetwork,
			ID:   networkEdgeRef,
			Name: "edge",
		})
	}
	if hasPendingDeployIntent(net.Plan.Foundation.OnDeploy) && !types.NetworkFoundationComplete(net) {
		*pending = append(*pending, LiveComponent{
			Kind: common.ComponentKindNetwork,
			ID:   networkFoundationRef,
			Name: "foundation",
		})
	}
}

func appendPendingCredentialComponents(project types.Project, pending *[]LiveComponent) {
	aws := project.StateProvider.AWS
	if hasPendingDeployIntent(project.Credentials.DockerHub.OnDeploy) &&
		(aws == nil || aws.Secrets.DockerHub.CredentialsSecretARN == "") {
		*pending = append(*pending, LiveComponent{
			Kind: common.ComponentKindCredentials,
			ID:   credentialDockerHubID,
			Name: "Docker Hub",
		})
	}
	if hasPendingDeployIntent(project.Credentials.HuggingFace.OnDeploy) &&
		(aws == nil || aws.Secrets.HuggingFace.CredentialsSecretARN == "") {
		*pending = append(*pending, LiveComponent{
			Kind: common.ComponentKindCredentials,
			ID:   credentialHuggingFaceID,
			Name: "Hugging Face",
		})
	}
}
