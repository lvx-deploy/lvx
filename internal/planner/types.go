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
	"lvx-deploy/internal/deploy/pipeline"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/plan"
)

// Operation represents a single operation in the execution plan
type Operation struct {
	// Identification
	Phase         pipeline.ID          // Execution phase that owns this display operation
	Number        int                  // Sequential number (1, 2, 3, etc.)
	Total         int                  // Total number of operations
	Action        common.Action        // CREATE, UPDATE, DELETE
	ComponentType common.ComponentKind // network, model, service, etc.
	ComponentID   string               // The component ID
	ComponentName string               // Optional component name
	Rewire        bool                 // Endpoint UPDATE that only re-applies ALB routing (no plan entry change)

	// Component data
	Component any // The actual component object
}

// DiffResult contains the comparison between plan and state files
type DiffResult struct {
	Plan  *types.Project
	State *types.Project

	ProjectStorage ProjectStorageDiff
	AuthManifests  AuthManifestDiff
	Project        ProjectDiff
	Credentials    CredentialsDiff
	Models         ModelDiff
	Images         ImageDiff
	Network        NetworkDiff
	Services       ServiceDiff
	Endpoints      EndpointDiff
	Keys           KeyDiff
}

// OperationCount returns the number of visible operations projected from the phase sequence.
func (d *DiffResult) OperationCount() int {
	return len(buildOperationOrderFromDiff(d))
}

// HasForwardIntent reports whether any non-delete deploy intent would run without project-delete suppression.
func (d *DiffResult) HasForwardIntent() bool {
	if d == nil {
		return false
	}
	return d.ProjectStorage.HasForwardIntent() ||
		d.AuthManifests.HasForwardIntent() ||
		d.Credentials.HasForwardIntent() ||
		d.Models.HasForwardIntent() ||
		d.Images.HasForwardIntent() ||
		d.Network.HasForwardIntent() ||
		d.Services.HasForwardIntent() ||
		d.Endpoints.HasForwardIntent() ||
		d.Keys.HasForwardIntent()
}

// SuppressForwardIntent clears create/update/staging intent while project delete is pending.
func (d *DiffResult) SuppressForwardIntent() {
	if d == nil {
		return
	}
	d.ProjectStorage.SuppressForwardIntent()
	d.AuthManifests.SuppressForwardIntent()
	d.Credentials.SuppressForwardIntent()
	d.Models.SuppressForwardIntent()
	d.Images.SuppressForwardIntent()
	d.Network.SuppressForwardIntent()
	d.Services.SuppressForwardIntent()
	d.Endpoints.SuppressForwardIntent()
	d.Keys.SuppressForwardIntent()
}

// NetworkDiff tracks whether the singleton network needs to be created, updated, or destroyed.
type NetworkDiff struct {
	ToCreateFoundation *types.Network
	ToRepairFoundation *types.Network
	ToCreateEdge       *types.Network
	ToDeleteEdge       *types.Network
	ToUpdate           *types.Network
	ToDestroy          *types.Network
}

// Count returns the total number of operations for the network.
func (d NetworkDiff) Count() int {
	count := 0
	if d.ToCreateFoundation != nil {
		count++
	}
	if d.ToRepairFoundation != nil {
		count++
	}
	if d.ToCreateEdge != nil {
		count++
	}
	if d.ToDeleteEdge != nil {
		count++
	}
	if d.ToUpdate != nil {
		count++
	}
	if d.ToDestroy != nil {
		count++
	}
	return count
}

// HasForwardIntent reports network create/update intent suppressed during project delete.
func (d NetworkDiff) HasForwardIntent() bool {
	return d.ToCreateFoundation != nil ||
		d.ToRepairFoundation != nil ||
		d.ToCreateEdge != nil ||
		d.ToUpdate != nil
}

// SuppressForwardIntent clears network create/update intent; delete paths are preserved.
func (d *NetworkDiff) SuppressForwardIntent() {
	d.ToCreateFoundation = nil
	d.ToRepairFoundation = nil
	d.ToCreateEdge = nil
	d.ToUpdate = nil
}

// ServiceDiff tracks which services need to be created, updated, or destroyed.
type ServiceDiff struct {
	ToCreate  []types.Service
	ToUpdate  []types.Service
	ToDestroy []types.Service
}

// Count returns the total number of operations for services.
func (d ServiceDiff) Count() int { return len(d.ToCreate) + len(d.ToUpdate) + len(d.ToDestroy) }

// HasForwardIntent reports service create/update intent suppressed during project delete.
func (d ServiceDiff) HasForwardIntent() bool {
	return len(d.ToCreate) > 0 || len(d.ToUpdate) > 0
}

// SuppressForwardIntent clears create/update intent; ToDestroy is preserved.
func (d *ServiceDiff) SuppressForwardIntent() {
	d.ToCreate = nil
	d.ToUpdate = nil
}

// EndpointDiff tracks which endpoints need to be created, updated, or destroyed.
type EndpointDiff struct {
	ToCreate  []types.Endpoint
	ToUpdate  []types.Endpoint
	ToRewire  []types.Endpoint // HTTP routing stale vs current network edge (plan visibility + deploy order)
	ToDestroy []types.Endpoint
}

// Count returns the total number of operations for endpoints.
func (d EndpointDiff) Count() int {
	return len(d.ToCreate) + len(d.ToUpdate) + len(d.ToRewire) + len(d.ToDestroy)
}

// HasForwardIntent reports endpoint create/update intent suppressed during project delete.
func (d EndpointDiff) HasForwardIntent() bool {
	return len(d.ToCreate) > 0 || len(d.ToUpdate) > 0 || len(d.ToRewire) > 0
}

// SuppressForwardIntent clears create/update/rewire intent; ToDestroy is preserved.
func (d *EndpointDiff) SuppressForwardIntent() {
	d.ToCreate = nil
	d.ToUpdate = nil
	d.ToRewire = nil
}

// KeyDiff tracks which keys need to be created, updated, or destroyed.
type KeyDiff struct {
	ToCreate  []types.Key
	ToUpdate  []types.Key
	ToRotate  []types.Key
	ToDestroy []types.Key
}

// Count returns the total number of operations for keys.
func (d KeyDiff) Count() int {
	return len(d.ToCreate) + len(d.ToUpdate) + len(d.ToRotate) + len(d.ToDestroy)
}

// HasForwardIntent reports key create/update/rotate intent suppressed during project delete.
func (d KeyDiff) HasForwardIntent() bool {
	return len(d.ToCreate) > 0 || len(d.ToUpdate) > 0 || len(d.ToRotate) > 0
}

// SuppressForwardIntent clears create/update/rotate intent; ToDestroy is preserved.
func (d *KeyDiff) SuppressForwardIntent() {
	d.ToCreate = nil
	d.ToUpdate = nil
	d.ToRotate = nil
}

// ProjectStorageDiff tracks project-scoped S3 staging bucket that must exist before staging.
type ProjectStorageDiff struct {
	NeedsBucket bool
}

// Count returns the number of pending project storage operations.
func (d ProjectStorageDiff) Count() int {
	if d.NeedsBucket {
		return 1
	}
	return 0
}

// HasForwardIntent reports create/update/staging intent suppressed during project delete.
func (d ProjectStorageDiff) HasForwardIntent() bool { return d.NeedsBucket }

// SuppressForwardIntent clears non-delete project storage intent.
func (d *ProjectStorageDiff) SuppressForwardIntent() { *d = ProjectStorageDiff{} }

// AuthManifestDiff tracks services whose desired auth policy has not yet been
// durably written to project storage. Standalone requests one synthetic plan
// operation when no key/endpoint/service operation already carries the sync.
type AuthManifestDiff struct {
	ServiceIDs []string
	Standalone bool
}

// Count returns one grouped operation when reconciliation must stand alone.
func (d AuthManifestDiff) Count() int {
	if d.Standalone && len(d.ServiceIDs) > 0 {
		return 1
	}
	return 0
}

// HasForwardIntent reports pending manifest reconciliation.
func (d AuthManifestDiff) HasForwardIntent() bool { return len(d.ServiceIDs) > 0 }

// SuppressForwardIntent clears reconciliation during project teardown.
func (d *AuthManifestDiff) SuppressForwardIntent() { *d = AuthManifestDiff{} }

// ProjectDiff tracks project-level lifecycle (shell delete pending, etc.).
type ProjectDiff struct {
	DeletePending  bool
	ToDestroyShell bool
	// SuppressedForwardWork is set when create/update/staging intent was dropped because DeletePending.
	SuppressedForwardWork bool
}

// Count returns the number of pending project-level deploy operations.
func (d ProjectDiff) Count() int {
	if d.ToDestroyShell {
		return 1
	}
	return 0
}

// CredentialsDiff tracks Secrets Manager credential lifecycle for the project.
type CredentialsDiff struct {
	DockerHubSecret   common.Action // CREATE, UPDATE, or DELETE when Docker Hub credentials drift
	HuggingFaceSecret common.Action // CREATE or DELETE when Hugging Face credentials drift
}

// Count returns the number of pending credential operations.
func (d CredentialsDiff) Count() int {
	n := 0
	if d.DockerHubSecret != "" && d.DockerHubSecret != common.ActionNoop {
		n++
	}
	if d.HuggingFaceSecret != "" && d.HuggingFaceSecret != common.ActionNoop {
		n++
	}
	return n
}

// HasForwardIntent reports credential create/update intent suppressed during project delete.
func (d CredentialsDiff) HasForwardIntent() bool {
	return d.DockerHubSecret == common.ActionCreate || d.DockerHubSecret == common.ActionUpdate ||
		d.HuggingFaceSecret == common.ActionCreate || d.HuggingFaceSecret == common.ActionUpdate
}

// SuppressForwardIntent clears credential intent except planned DELETE.
func (d *CredentialsDiff) SuppressForwardIntent() {
	if d.DockerHubSecret != common.ActionDelete {
		d.DockerHubSecret = ""
	}
	if d.HuggingFaceSecret != common.ActionDelete {
		d.HuggingFaceSecret = ""
	}
}

// ModelDiff tracks which models need to be staged or deleted.
type ModelDiff struct {
	ToStage           []plan.Model
	ToDestroy         []plan.Model
	NeedsWorkerCreate bool
	RunningWorker     *common.StagingWorkerSnapshot
}

// Count returns the total number of operations for models.
func (d ModelDiff) Count() int { return len(d.ToStage) + len(d.ToDestroy) }

// HasForwardIntent reports model staging intent suppressed during project delete.
func (d ModelDiff) HasForwardIntent() bool {
	return len(d.ToStage) > 0 || d.NeedsWorkerCreate || d.RunningWorker != nil
}

// SuppressForwardIntent clears staging intent; ToDestroy is preserved.
func (d *ModelDiff) SuppressForwardIntent() {
	d.ToStage = nil
	d.NeedsWorkerCreate = false
	d.RunningWorker = nil
}

// ImageDiff tracks which images need to be built or deleted.
type ImageDiff struct {
	ToBuild   []plan.Image
	ToDestroy []plan.Image
	Stale     []plan.Image
}

// Count returns the total number of build and delete operations for images.
func (d ImageDiff) Count() int { return len(d.ToBuild) + len(d.ToDestroy) }

// HasForwardIntent reports image build intent suppressed during project delete.
func (d ImageDiff) HasForwardIntent() bool {
	return len(d.ToBuild) > 0 || len(d.Stale) > 0
}

// SuppressForwardIntent clears build/stale intent; ToDestroy is preserved.
func (d *ImageDiff) SuppressForwardIntent() {
	d.ToBuild = nil
	d.Stale = nil
}
