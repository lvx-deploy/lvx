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

import "lvx-deploy/internal/types/common"

// HasNetworkFoundationWork reports whether the plan includes foundation create, repair, or update.
func (p *ExecutionPlan) HasNetworkFoundationWork() bool {
	if p == nil {
		return false
	}
	for _, op := range p.Operations {
		if op.ComponentType != common.ComponentKindNetwork {
			continue
		}
		if (op.ComponentID == NetworkFoundationComponentID || op.ComponentID == NetworkFoundationRepairComponentID) &&
			(op.Action == common.ActionCreate || op.Action == common.ActionRepair || op.Action == common.ActionUpdate) {
			return true
		}
	}
	return false
}

// HasNetworkEdgeDelete reports whether the plan includes edge delete.
func (p *ExecutionPlan) HasNetworkEdgeDelete() bool {
	if p == nil {
		return false
	}
	for _, op := range p.Operations {
		if op.ComponentType == common.ComponentKindNetwork && op.Action == common.ActionDelete &&
			op.ComponentID == "network-edge" {
			return true
		}
	}
	return false
}

// HasNetworkEdgeCreate reports whether the plan includes edge create or update.
func (p *ExecutionPlan) HasNetworkEdgeCreate() bool {
	if p == nil {
		return false
	}
	for _, op := range p.Operations {
		if op.ComponentType != common.ComponentKindNetwork || op.ComponentID != "network-edge" {
			continue
		}
		if op.Action == common.ActionCreate || op.Action == common.ActionUpdate {
			return true
		}
	}
	return false
}

// HasNetworkDestroy reports whether the plan includes full network delete.
func (p *ExecutionPlan) HasNetworkDestroy() bool {
	if p == nil {
		return false
	}
	return p.Diff.Network.ToDestroy != nil
}

// HasProjectDeletePending reports whether the plan marks the whole project for deletion.
func (p *ExecutionPlan) HasProjectDeletePending() bool {
	return p != nil && p.Diff.Project.DeletePending
}

// HasProjectShellDelete reports whether project shell teardown is planned.
func (p *ExecutionPlan) HasProjectShellDelete() bool {
	return p != nil && p.Diff.Project.ToDestroyShell
}

// HasPendingWork reports whether deploy would run any operations.
func (p *ExecutionPlan) HasPendingWork() bool {
	return p != nil && len(p.Operations) > 0
}

// NeedsAuthManifestSync reports whether desired auth policy differs from the
// last successfully written service manifests.
func (p *ExecutionPlan) NeedsAuthManifestSync() bool {
	return p != nil && p.Diff != nil && len(p.Diff.AuthManifests.ServiceIDs) > 0
}

// NeedsProjectStorage reports whether project storage is in the plan.
func (p *ExecutionPlan) NeedsProjectStorage() bool {
	return p != nil && p.Diff.ProjectStorage.NeedsBucket
}

// NeedsModelStaging reports whether model staging work is planned.
func (p *ExecutionPlan) NeedsModelStaging() bool {
	return p != nil && (len(p.Diff.Models.ToStage) > 0 || p.Diff.Models.NeedsWorkerCreate)
}

// NeedsImageBuild reports whether image build work is planned.
func (p *ExecutionPlan) NeedsImageBuild() bool {
	return p != nil && len(p.Diff.Images.ToBuild) > 0
}

// NeedsCredentialsDeploy reports whether credential ops are planned.
func (p *ExecutionPlan) NeedsCredentialsDeploy() bool {
	if p == nil {
		return false
	}
	c := p.Diff.Credentials
	return (c.DockerHubSecret != "" && c.DockerHubSecret != common.ActionNoop) ||
		(c.HuggingFaceSecret != "" && c.HuggingFaceSecret != common.ActionNoop)
}

// HasServiceDeployWork reports whether services will be created or updated.
func (p *ExecutionPlan) HasServiceDeployWork() bool {
	if p == nil {
		return false
	}
	return len(p.Diff.Services.ToCreate)+len(p.Diff.Services.ToUpdate) > 0
}

// HasEndpointDeployWork reports whether endpoints will be created or updated.
func (p *ExecutionPlan) HasEndpointDeployWork() bool {
	if p == nil {
		return false
	}
	return len(p.Diff.Endpoints.ToCreate)+len(p.Diff.Endpoints.ToUpdate)+len(p.Diff.Endpoints.ToRewire) > 0
}

// HasKeyDeployWork reports whether keys will be created, updated, or rotated.
func (p *ExecutionPlan) HasKeyDeployWork() bool {
	if p == nil {
		return false
	}
	return len(p.Diff.Keys.ToCreate)+len(p.Diff.Keys.ToUpdate)+len(p.Diff.Keys.ToRotate) > 0
}
