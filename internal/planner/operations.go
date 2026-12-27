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

package planner

import (
	"fmt"

	"lvx-deploy/internal/deploy/pipeline"
	"lvx-deploy/internal/network"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/plan"
)

const (
	ProjectStorageComponentID         = "project-storage"
	ProjectComponentID                = "project"
	DockerHubCredentialsComponentID   = "docker-hub-credentials"
	HuggingFaceCredentialsComponentID = "hugging-face-credentials"
	LvxAuthBinariesComponentID        = "lvx-auth-binaries"
	AuthManifestsComponentID          = "service-auth-manifests"
)

// buildOperationOrder projects visible operations from the deployment phase sequence.
func (p *Planner) buildOperationOrder() []Operation {
	var operations []Operation
	counter := 1
	earlyImages, lateImages := ImageDeletesForOperationOrder(p.planServices(), p.diff.Images)
	for _, phase := range pipeline.Sequence() {
		for _, projection := range phase.Display {
			var next []Operation
			switch projection {
			case pipeline.FoundationCreateOp:
				next = p.buildNetworkFoundationCreateOp(&counter, 0)
			case pipeline.FoundationRepairOp:
				next = p.buildNetworkFoundationRepairOp(&counter, 0)
			case pipeline.EdgeDeleteEarlyOp:
				next = p.buildNetworkEdgeDeleteBeforeRecreateOp(&counter, 0)
			case pipeline.StorageOp:
				next = p.buildProjectStorageOps(&counter, 0)
			case pipeline.CredentialsOp:
				next = p.buildCredentialsOps(&counter, 0)
			case pipeline.ModelStageOp:
				next = p.buildModelStageOps(&counter, 0)
			case pipeline.ImageDeleteEarlyOp:
				next = numberedOps(earlyImages, &counter, 0, common.ActionDelete, common.ComponentKindImage, imageOpRef)
			case pipeline.AuthBinariesOp:
				next = p.buildLvxAuthStageOp(&counter, 0)
			case pipeline.ImageBuildOp:
				next = numberedOps(p.diff.Images.ToBuild, &counter, 0, common.ActionStaging, common.ComponentKindImage, imageOpRef)
			case pipeline.EdgeApplyOp:
				next = p.buildNetworkEdgeCreateOp(&counter, 0)
			case pipeline.NetworkUpdateOp:
				next = p.buildNetworkUpdateOp(&counter, 0)
			case pipeline.KeyDeleteOp:
				next = numberedOps(p.diff.Keys.ToDestroy, &counter, 0, common.ActionDelete, common.ComponentKindKey, keyOpRef)
			case pipeline.EndpointDeleteOp:
				next = numberedOps(p.diff.Endpoints.ToDestroy, &counter, 0, common.ActionDelete, common.ComponentKindEndpoint, endpointOpRef)
			case pipeline.EndpointRewireOp:
				next = p.appendEndpointRewireOps(operations, &counter, 0)
			case pipeline.ServiceDeleteOp:
				next = numberedOps(p.diff.Services.ToDestroy, &counter, 0, common.ActionDelete, common.ComponentKindService, serviceOpRef)
			case pipeline.ServiceCreateOp:
				next = numberedOps(p.diff.Services.ToCreate, &counter, 0, common.ActionCreate, common.ComponentKindService, serviceOpRef)
			case pipeline.ServiceUpdateOp:
				next = numberedOps(p.diff.Services.ToUpdate, &counter, 0, common.ActionUpdate, common.ComponentKindService, serviceOpRef)
			case pipeline.ModelDeleteOp:
				next = numberedOps(p.diff.Models.ToDestroy, &counter, 0, common.ActionDelete, common.ComponentKindModel, modelOpRef)
			case pipeline.ImageDeleteOp:
				next = numberedOps(lateImages, &counter, 0, common.ActionDelete, common.ComponentKindImage, imageOpRef)
			case pipeline.EdgeDeleteLateOp:
				next = p.buildNetworkEdgeDeleteAfterServicesOp(&counter, 0)
			case pipeline.FoundationDeleteOp:
				next = p.buildNetworkDeleteOp(&counter, 0)
			case pipeline.EndpointCreateOp:
				next = numberedOps(p.diff.Endpoints.ToCreate, &counter, 0, common.ActionCreate, common.ComponentKindEndpoint, endpointOpRef)
			case pipeline.EndpointUpdateOp:
				next = numberedOps(p.diff.Endpoints.ToUpdate, &counter, 0, common.ActionUpdate, common.ComponentKindEndpoint, endpointOpRef)
			case pipeline.KeyCreateOp:
				next = numberedOps(p.diff.Keys.ToCreate, &counter, 0, common.ActionCreate, common.ComponentKindKey, keyOpRef)
			case pipeline.KeyRotateOp:
				next = numberedOps(p.diff.Keys.ToRotate, &counter, 0, common.ActionRotate, common.ComponentKindKey, keyOpRef)
			case pipeline.KeyUpdateOp:
				next = numberedOps(p.diff.Keys.ToUpdate, &counter, 0, common.ActionUpdate, common.ComponentKindKey, keyOpRef)
			case pipeline.AuthManifestOp:
				next = p.buildAuthManifestSyncOp(&counter, 0)
			case pipeline.ProjectDeleteOp:
				next = p.buildProjectShellDeleteOp(&counter, 0)
			default:
				panic(fmt.Sprintf("unbound deployment projection %q", projection))
			}
			for i := range next {
				next[i].Phase = phase.ID
			}
			operations = append(operations, next...)
		}
	}
	for i := range operations {
		operations[i].Number, operations[i].Total = i+1, len(operations)
	}
	return operations
}

func (p *Planner) buildAuthManifestSyncOp(counter *int, total int) []Operation {
	if !p.diff.AuthManifests.Standalone || len(p.diff.AuthManifests.ServiceIDs) == 0 {
		return nil
	}
	op := Operation{
		Number:        *counter,
		Total:         total,
		Action:        common.ActionUpdate,
		ComponentType: common.ComponentKindAuthManifest,
		ComponentID:   AuthManifestsComponentID,
		ComponentName: "Service auth manifests",
		Component:     append([]string(nil), p.diff.AuthManifests.ServiceIDs...),
	}
	*counter++
	return []Operation{op}
}

func (p *Planner) buildProjectShellDeleteOp(counter *int, total int) []Operation {
	if !p.diff.Project.ToDestroyShell {
		return nil
	}
	op := Operation{
		Number:        *counter,
		Total:         total,
		Action:        common.ActionDelete,
		ComponentType: common.ComponentKindProject,
		ComponentID:   ProjectComponentID,
		ComponentName: "Project shell",
	}
	*counter++
	return []Operation{op}
}

// CREATE operation builders

func (p *Planner) buildNetworkFoundationCreateOp(counter *int, total int) []Operation {
	if p.diff.Network.ToCreateFoundation == nil {
		return nil
	}
	net := p.diff.Network.ToCreateFoundation
	op := Operation{
		Number:        *counter,
		Total:         total,
		Action:        common.ActionCreate,
		ComponentType: common.ComponentKindNetwork,
		ComponentID:   NetworkFoundationComponentID,
		ComponentName: "foundation",
		Component:     net,
	}
	*counter++
	return []Operation{op}
}

func (p *Planner) buildNetworkFoundationRepairOp(counter *int, total int) []Operation {
	if p.diff.Network.ToRepairFoundation == nil {
		return nil
	}
	net := p.diff.Network.ToRepairFoundation
	name := "foundation repair"
	if p.state != nil && p.state.Network != nil &&
		network.FoundationZoneExpansionDesiredRuntime(net, p.state.Network) {
		zones := net.Plan.FoundationZoneCount()
		if zones < 1 {
			zones = plan.DefaultNetworkZoneCount
		}
		name = fmt.Sprintf("foundation (expand to %d zones)", zones)
	}
	op := Operation{
		Number:        *counter,
		Total:         total,
		Action:        common.ActionRepair,
		ComponentType: common.ComponentKindNetwork,
		ComponentID:   NetworkFoundationRepairComponentID,
		ComponentName: name,
		Component:     net,
	}
	*counter++
	return []Operation{op}
}

func (p *Planner) buildNetworkEdgeCreateOp(counter *int, total int) []Operation {
	if p.diff.Network.ToCreateEdge == nil {
		return nil
	}
	net := p.diff.Network.ToCreateEdge
	action := common.ActionCreate
	if net.Plan.Edge.OnDeploy == common.ActionUpdate {
		action = common.ActionUpdate
	}
	op := Operation{
		Number:        *counter,
		Total:         total,
		Action:        action,
		ComponentType: common.ComponentKindNetwork,
		ComponentID:   NetworkEdgeComponentID,
		ComponentName: "edge",
		Component:     net,
	}
	*counter++
	return []Operation{op}
}

func (p *Planner) buildNetworkEdgeDeleteBeforeRecreateOp(counter *int, total int) []Operation {
	if p.diff.Network.ToDeleteEdge == nil || p.diff.Network.ToCreateEdge == nil {
		return nil
	}
	return p.buildNetworkEdgeDeleteOp(counter, total)
}

func (p *Planner) buildNetworkEdgeDeleteAfterServicesOp(counter *int, total int) []Operation {
	if p.diff.Network.ToDeleteEdge == nil || p.diff.Network.ToCreateEdge != nil {
		return nil
	}
	return p.buildNetworkEdgeDeleteOp(counter, total)
}

func (p *Planner) buildNetworkEdgeDeleteOp(counter *int, total int) []Operation {
	if p.diff.Network.ToDeleteEdge == nil {
		return nil
	}
	net := p.diff.Network.ToDeleteEdge
	op := Operation{
		Number:        *counter,
		Total:         total,
		Action:        common.ActionDelete,
		ComponentType: common.ComponentKindNetwork,
		ComponentID:   NetworkEdgeComponentID,
		ComponentName: "edge",
		Component:     net,
	}
	*counter++
	return []Operation{op}
}

// UPDATE operation builders

func (p *Planner) buildNetworkUpdateOp(counter *int, total int) []Operation {
	var ops []Operation
	if p.diff.Network.ToUpdate != nil {
		if p.diff.Network.ToCreateFoundation != nil || p.diff.Network.ToRepairFoundation != nil {
			return nil
		}
		net := p.diff.Network.ToUpdate
		ops = append(ops, Operation{
			Number:        *counter,
			Total:         total,
			Action:        common.ActionUpdate,
			ComponentType: common.ComponentKindNetwork,
			ComponentID:   NetworkFoundationComponentID,
			ComponentName: "network",
			Component:     net,
		})
		*counter++
	}
	return ops
}

func (p *Planner) appendEndpointRewireOps(existing []Operation, counter *int, total int) []Operation {
	var ops []Operation
	for _, endpoint := range p.diff.Endpoints.ToRewire {
		if operationListsEndpoint(existing, endpoint.ID) || operationListsEndpoint(ops, endpoint.ID) {
			continue
		}
		ops = append(ops, Operation{
			Number:        *counter,
			Total:         total,
			Action:        common.ActionUpdate,
			ComponentType: common.ComponentKindEndpoint,
			ComponentID:   endpoint.ID,
			ComponentName: endpoint.Plan.Name,
			Rewire:        true,
			Component:     endpoint,
		})
		*counter++
	}
	return ops
}

func (p *Planner) buildNetworkDeleteOp(counter *int, total int) []Operation {
	var ops []Operation
	if p.diff.Network.ToDestroy != nil {
		net := p.diff.Network.ToDestroy
		ops = append(ops, Operation{
			Number:        *counter,
			Total:         total,
			Action:        common.ActionDelete,
			ComponentType: common.ComponentKindNetwork,
			ComponentID:   NetworkFoundationComponentID,
			ComponentName: "foundation",
			Component:     net,
		})
		*counter++
	}
	return ops
}

// STAGING operation builders

func (p *Planner) buildLvxAuthStageOp(counter *int, total int) []Operation {
	if len(p.diff.Images.ToBuild) == 0 {
		return nil
	}
	op := Operation{
		Number:        *counter,
		Total:         total,
		Action:        common.ActionStaging,
		ComponentType: common.ComponentKindAuthBinaries,
		ComponentID:   LvxAuthBinariesComponentID,
		ComponentName: "lvx-auth sidecar binaries",
	}
	*counter++
	return []Operation{op}
}

func (p *Planner) buildProjectStorageOps(counter *int, total int) []Operation {
	if !p.diff.ProjectStorage.NeedsBucket {
		return nil
	}
	op := Operation{
		Number:        *counter,
		Total:         total,
		Action:        common.ActionCreate,
		ComponentType: common.ComponentKindProjectStorage,
		ComponentID:   ProjectStorageComponentID,
		ComponentName: "Project storage",
	}
	*counter++
	return []Operation{op}
}

func (p *Planner) buildCredentialsOps(counter *int, total int) []Operation {
	var ops []Operation
	if action := p.diff.Credentials.DockerHubSecret; action != "" && action != common.ActionNoop {
		ops = append(ops, Operation{
			Number:        *counter,
			Total:         total,
			Action:        action,
			ComponentType: common.ComponentKindCredentials,
			ComponentID:   DockerHubCredentialsComponentID,
			ComponentName: "Docker Hub credentials",
		})
		*counter++
	}
	if action := p.diff.Credentials.HuggingFaceSecret; action != "" && action != common.ActionNoop {
		ops = append(ops, Operation{
			Number:        *counter,
			Total:         total,
			Action:        action,
			ComponentType: common.ComponentKindCredentials,
			ComponentID:   HuggingFaceCredentialsComponentID,
			ComponentName: "Hugging Face credentials",
		})
		*counter++
	}
	return ops
}

func (p *Planner) buildModelStageOps(counter *int, total int) []Operation {
	ops := numberedOps(p.diff.Models.ToStage, counter, total, common.ActionStaging, common.ComponentKindModel, modelOpRef)
	if p.diff.Models.NeedsWorkerCreate {
		ops = append(ops, Operation{
			Number:        *counter,
			Total:         total,
			Action:        common.ActionStaging,
			ComponentType: common.ComponentKindStagingWorker,
			ComponentID:   ModelStagingWorkerComponentID,
			ComponentName: "Model staging worker",
		})
		*counter++
	}
	return ops
}

func (p *Planner) planServices() []types.Service {
	if p.plan != nil {
		return p.plan.Services
	}
	if p.diff != nil && p.diff.Plan != nil {
		return p.diff.Plan.Services
	}
	return nil
}

func numberedOps[T any](items []T, counter *int, total int, action common.Action, kind common.ComponentKind, ref func(T) (id, name string)) []Operation {
	var ops []Operation
	for _, item := range items {
		id, name := ref(item)
		ops = append(ops, Operation{
			Number:        *counter,
			Total:         total,
			Action:        action,
			ComponentType: kind,
			ComponentID:   id,
			ComponentName: name,
			Component:     item,
		})
		*counter++
	}
	return ops
}

func serviceOpRef(s types.Service) (id, name string)   { return s.ID, s.Plan.Name }
func endpointOpRef(e types.Endpoint) (id, name string) { return e.ID, e.Plan.Name }
func keyOpRef(k types.Key) (id, name string)           { return k.ID, k.Plan.Name }
func modelOpRef(m plan.Model) (id, name string)        { return m.ID, m.Name }
func imageOpRef(img plan.Image) (id, name string)      { return img.ID, img.Name }
