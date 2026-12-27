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
	plantypes "lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

const (
	networkEdgeRef          = "network-edge"
	networkFoundationRef    = "network-foundation"
	credentialDockerHubID   = "docker-hub"
	credentialHuggingFaceID = "hugging-face"
)

// LiveComponent is a deployed plan component that blocks shell-only project deletion.
type LiveComponent struct {
	Kind common.ComponentKind
	ID   string
	Name string
}

// LiveComponents returns deployed components not already planned for deletion.
func LiveComponents(project types.Project) []LiveComponent {
	var blockers []LiveComponent
	appendKeyBlockers(project, &blockers)
	appendEndpointBlockers(project, &blockers)
	appendServiceBlockers(project, &blockers)
	appendNetworkBlockers(project, &blockers)
	appendImageBlockers(project, &blockers)
	appendModelBlockers(project, &blockers)
	appendCredentialBlockers(project, &blockers)
	sortLiveComponents(blockers)
	return blockers
}

// CanPlanForDeletion reports whether project shell deletion can be planned now.
func CanPlanForDeletion(project types.Project) (bool, []LiveComponent) {
	blockers := LiveComponents(project)
	return len(blockers) == 0, blockers
}

// PlanForDeletion sets on_deploy: DELETE on the plan project root.
func PlanForDeletion(plan *plantypes.Project) {
	if plan == nil {
		return
	}
	plan.OnDeploy = common.ActionDelete
}

// Restore clears on_deploy: DELETE on the plan project root.
// Returns true when the project was planned for deletion.
func Restore(plan *plantypes.Project) bool {
	if plan == nil || plan.OnDeploy != common.ActionDelete {
		return false
	}
	plan.OnDeploy = ""
	return true
}

func appendKeyBlockers(project types.Project, blockers *[]LiveComponent) {
	for _, key := range project.Keys {
		if key.OnDeploy == common.ActionDelete {
			continue
		}
		if !keyDeployed(project.Keys, key.ID) {
			continue
		}
		*blockers = append(*blockers, LiveComponent{
			Kind: common.ComponentKindKey,
			ID:   key.ID,
			Name: key.Plan.Name,
		})
	}
}

func appendEndpointBlockers(project types.Project, blockers *[]LiveComponent) {
	for _, ep := range project.Endpoints {
		if ep.OnDeploy == common.ActionDelete {
			continue
		}
		if !endpointDeployed(project.Endpoints, ep.ID) {
			continue
		}
		*blockers = append(*blockers, LiveComponent{
			Kind: common.ComponentKindEndpoint,
			ID:   ep.ID,
			Name: ep.Plan.Name,
		})
	}
}

func appendServiceBlockers(project types.Project, blockers *[]LiveComponent) {
	for _, srv := range project.Services {
		if srv.OnDeploy == common.ActionDelete {
			continue
		}
		if !serviceDeployed(project.Services, srv.ID) {
			continue
		}
		*blockers = append(*blockers, LiveComponent{
			Kind: common.ComponentKindService,
			ID:   srv.ID,
			Name: srv.Plan.Name,
		})
	}
}

func appendNetworkBlockers(project types.Project, blockers *[]LiveComponent) {
	if project.Network == nil {
		return
	}
	net := project.Network
	if types.NetworkEdgeComplete(net) && net.Plan.Edge.OnDeploy != common.ActionDelete {
		*blockers = append(*blockers, LiveComponent{
			Kind: common.ComponentKindNetwork,
			ID:   networkEdgeRef,
			Name: "edge",
		})
	}
	if networkFoundationHasCloudResources(net) && net.Plan.Foundation.OnDeploy != common.ActionDelete {
		*blockers = append(*blockers, LiveComponent{
			Kind: common.ComponentKindNetwork,
			ID:   networkFoundationRef,
			Name: "foundation",
		})
	}
}

func networkFoundationHasCloudResources(net *types.Network) bool {
	if net == nil {
		return false
	}
	if types.NetworkFoundationComplete(net) {
		return true
	}
	awsState := net.State.AWS
	if awsState == nil {
		return false
	}
	if journal := awsState.DeployJournal; journal != nil && len(journal.Resources) > 0 {
		return true
	}
	foundation := awsState.Foundation
	if foundation.VPC.ID != "" || foundation.IGW.ID != "" {
		return true
	}
	for _, subnet := range foundation.Subnets {
		if subnet.ID != "" {
			return true
		}
	}
	for _, routeTable := range foundation.RouteTables {
		if routeTable.ID != "" {
			return true
		}
	}
	return false
}

func appendImageBlockers(project types.Project, blockers *[]LiveComponent) {
	for _, img := range project.Assets.Images {
		if img.OnDeploy == common.ActionDelete {
			continue
		}
		if !imageDeployed(project.Assets.StateImages, img.ID) {
			continue
		}
		*blockers = append(*blockers, LiveComponent{
			Kind: common.ComponentKindImage,
			ID:   img.ID,
			Name: img.Name,
		})
	}
}

func appendModelBlockers(project types.Project, blockers *[]LiveComponent) {
	for _, mdl := range project.Assets.Models {
		if mdl.OnDeploy == common.ActionDelete {
			continue
		}
		if !modelDeployed(project.Assets.StateModels, mdl.ID) {
			continue
		}
		*blockers = append(*blockers, LiveComponent{
			Kind: common.ComponentKindModel,
			ID:   mdl.ID,
			Name: mdl.Name,
		})
	}
}

func appendCredentialBlockers(project types.Project, blockers *[]LiveComponent) {
	aws := project.StateProvider.AWS
	if aws == nil {
		return
	}
	if aws.Secrets.DockerHub.CredentialsSecretARN != "" &&
		project.Credentials.DockerHub.OnDeploy != common.ActionDelete {
		*blockers = append(*blockers, LiveComponent{
			Kind: common.ComponentKindCredentials,
			ID:   credentialDockerHubID,
			Name: "Docker Hub",
		})
	}
	if aws.Secrets.HuggingFace.CredentialsSecretARN != "" &&
		project.Credentials.HuggingFace.OnDeploy != common.ActionDelete {
		*blockers = append(*blockers, LiveComponent{
			Kind: common.ComponentKindCredentials,
			ID:   credentialHuggingFaceID,
			Name: "Hugging Face",
		})
	}
}

func keyDeployed(keys []types.Key, id string) bool {
	for _, k := range keys {
		if k.ID == id && k.State.Status != "" {
			return true
		}
	}
	return false
}

func endpointDeployed(endpoints []types.Endpoint, id string) bool {
	for _, e := range endpoints {
		if e.ID != id {
			continue
		}
		if e.State.Status != "" || endpointHasCloudResources(e.State.AWS) {
			return true
		}
	}
	return false
}

// endpointHasCloudResources keeps partially deployed endpoints in the plan for
// deletion even when a failure occurred before the endpoint status was set.
// Dropping such an endpoint can orphan its listener rule, which in turn prevents
// deletion of the service target group during cascade teardown.
func endpointHasCloudResources(awsState *state.EndpointAWS) bool {
	if awsState == nil {
		return false
	}
	if awsState.URL != "" || awsState.Hostname != "" || awsState.TargetHostname != "" ||
		awsState.TargetGroupARN != "" || awsState.CertificateARN != "" ||
		awsState.ListenerARN != "" || awsState.ListenerRuleARN != "" {
		return true
	}
	return awsState.DeployJournal != nil && len(awsState.DeployJournal.Resources) > 0
}

func serviceDeployed(services []types.Service, id string) bool {
	for _, s := range services {
		if s.ID == id && s.State.Status != "" {
			return true
		}
	}
	return false
}

func modelDeployed(stateModels []state.Model, id string) bool {
	for _, sm := range stateModels {
		if sm.ID == id && sm.Status != "" {
			return true
		}
	}
	return false
}

func imageDeployed(stateImages []state.Image, id string) bool {
	for _, si := range stateImages {
		if si.ID == id && si.Status != "" {
			return true
		}
	}
	return false
}
