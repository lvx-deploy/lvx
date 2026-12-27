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

// Package pipeline defines the ordered deployment contract. It contains no
// provider calls; execution and presentation bind behavior to these identities.
package pipeline

import "slices"

type ID string
type Projection string
type Condition string

type Phase struct {
	ID         ID
	Condition  Condition
	Checkpoint string
	Detachable bool
	Display    []Projection
}

const (
	Always                 Condition = "always"
	FoundationWork         Condition = "foundation work"
	EdgeRecreate           Condition = "edge recreate"
	StorageNeeded          Condition = "storage"
	CredentialsNeeded      Condition = "credentials"
	ModelStagingNeeded     Condition = "model staging"
	ImageBuildNeeded       Condition = "image build"
	EdgeApplyNeeded        Condition = "edge apply"
	KeyDeletesNeeded       Condition = "key deletes"
	EndpointDeletesNeeded  Condition = "endpoint deletes"
	PreServiceAuthNeeded   Condition = "pre-service auth"
	EndpointRewireNeeded   Condition = "endpoint rewire"
	ServiceWorkNeeded      Condition = "service work"
	ModelDeletesNeeded     Condition = "model deletes"
	ImageDeletesNeeded     Condition = "image deletes"
	EdgeDeleteNeeded       Condition = "edge delete"
	FoundationDeleteNeeded Condition = "foundation delete"
	EndpointApplyNeeded    Condition = "endpoint apply"
	KeyApplyNeeded         Condition = "key apply"
	PostDeployAuthNeeded   Condition = "post-deploy auth"
	ProjectDeleteNeeded    Condition = "project delete"
	LocalPurgeNeeded       Condition = "local purge"
)

const (
	Reconcile          ID = "reconcile"
	Foundation         ID = "foundation"
	EdgeDeleteEarly    ID = "edge_delete_early"
	Storage            ID = "storage"
	Credentials        ID = "credentials"
	ModelWorkers       ID = "model_workers"
	ModelWatch         ID = "model_watch"
	ImageDeleteEarly   ID = "image_delete_early"
	ImageWorkers       ID = "image_workers"
	ImageWatch         ID = "image_watch"
	EdgeApply          ID = "edge_apply"
	KeyDelete          ID = "key_delete"
	EndpointDelete     ID = "endpoint_delete"
	AuthBeforeServices ID = "auth_before_services"
	EndpointRewire     ID = "endpoint_rewire"
	Services           ID = "services"
	ModelDelete        ID = "model_delete"
	ImageDelete        ID = "image_delete"
	EdgeDeleteLate     ID = "edge_delete_late"
	FoundationDelete   ID = "foundation_delete"
	EndpointApply      ID = "endpoint_apply"
	KeyApply           ID = "key_apply"
	AuthAfterDeploy    ID = "auth_after_deploy"
	ProjectDelete      ID = "project_delete"
	ResumeWatch        ID = "resume_watch"
	FinalSave          ID = "final_save"
	LocalPurge         ID = "local_purge"
)

const (
	FoundationCreateOp Projection = "foundation_create"
	FoundationRepairOp Projection = "foundation_repair"
	EdgeDeleteEarlyOp  Projection = "edge_delete_early"
	StorageOp          Projection = "storage"
	CredentialsOp      Projection = "credentials"
	ModelStageOp       Projection = "model_stage"
	ImageDeleteEarlyOp Projection = "image_delete_early"
	AuthBinariesOp     Projection = "auth_binaries"
	ImageBuildOp       Projection = "image_build"
	EdgeApplyOp        Projection = "edge_apply"
	NetworkUpdateOp    Projection = "network_update"
	KeyDeleteOp        Projection = "key_delete"
	EndpointDeleteOp   Projection = "endpoint_delete"
	EndpointRewireOp   Projection = "endpoint_rewire"
	ServiceDeleteOp    Projection = "service_delete"
	ServiceCreateOp    Projection = "service_create"
	ServiceUpdateOp    Projection = "service_update"
	ModelDeleteOp      Projection = "model_delete"
	ImageDeleteOp      Projection = "image_delete"
	EdgeDeleteLateOp   Projection = "edge_delete_late"
	FoundationDeleteOp Projection = "foundation_delete"
	EndpointCreateOp   Projection = "endpoint_create"
	EndpointUpdateOp   Projection = "endpoint_update"
	KeyCreateOp        Projection = "key_create"
	KeyRotateOp        Projection = "key_rotate"
	KeyUpdateOp        Projection = "key_update"
	AuthManifestOp     Projection = "auth_manifest"
	ProjectDeleteOp    Projection = "project_delete"
)

// ordered is the only ordering of execution phases and display projections.
// Conditions describe applicability; their bindings stay in the executor.
var ordered = []Phase{
	{ID: Reconcile, Condition: Always, Checkpoint: "reconciled state"},
	{ID: Foundation, Condition: FoundationWork, Checkpoint: "foundation progress", Display: []Projection{FoundationCreateOp, FoundationRepairOp, NetworkUpdateOp}},
	{ID: EdgeDeleteEarly, Condition: EdgeRecreate, Checkpoint: "edge deletion", Display: []Projection{EdgeDeleteEarlyOp}},
	{ID: Storage, Condition: StorageNeeded, Checkpoint: "storage state", Display: []Projection{StorageOp}},
	{ID: Credentials, Condition: CredentialsNeeded, Checkpoint: "credentials state", Display: []Projection{CredentialsOp}},
	{ID: ModelWorkers, Condition: ModelStagingNeeded, Checkpoint: "worker state"},
	{ID: ModelWatch, Condition: ModelStagingNeeded, Checkpoint: "staging state", Detachable: true, Display: []Projection{ModelStageOp}},
	{ID: ImageDeleteEarly, Condition: ImageBuildNeeded, Checkpoint: "per image and early-delete progress", Display: []Projection{ImageDeleteEarlyOp}},
	{ID: ImageWorkers, Condition: ImageBuildNeeded, Checkpoint: "build worker state", Display: []Projection{AuthBinariesOp}},
	{ID: ImageWatch, Condition: ImageBuildNeeded, Checkpoint: "build result", Detachable: true, Display: []Projection{ImageBuildOp}},
	{ID: EdgeApply, Condition: EdgeApplyNeeded, Checkpoint: "edge progress", Display: []Projection{EdgeApplyOp}},
	{ID: KeyDelete, Condition: KeyDeletesNeeded, Checkpoint: "key deletion", Display: []Projection{KeyDeleteOp}},
	{ID: EndpointDelete, Condition: EndpointDeletesNeeded, Checkpoint: "endpoint deletion", Display: []Projection{EndpointDeleteOp}},
	{ID: AuthBeforeServices, Condition: PreServiceAuthNeeded, Checkpoint: "auth reconciliation"},
	{ID: EndpointRewire, Condition: EndpointRewireNeeded, Checkpoint: "routing progress", Display: []Projection{EndpointRewireOp}},
	{ID: Services, Condition: ServiceWorkNeeded, Checkpoint: "service progress", Detachable: true, Display: []Projection{ServiceDeleteOp, ServiceCreateOp, ServiceUpdateOp}},
	{ID: ModelDelete, Condition: ModelDeletesNeeded, Checkpoint: "per model", Display: []Projection{ModelDeleteOp}},
	{ID: ImageDelete, Condition: ImageDeletesNeeded, Checkpoint: "per image", Display: []Projection{ImageDeleteOp}},
	{ID: EdgeDeleteLate, Condition: EdgeDeleteNeeded, Checkpoint: "edge deletion", Display: []Projection{EdgeDeleteLateOp}},
	{ID: FoundationDelete, Condition: FoundationDeleteNeeded, Checkpoint: "foundation deletion", Display: []Projection{FoundationDeleteOp}},
	{ID: EndpointApply, Condition: EndpointApplyNeeded, Checkpoint: "endpoint progress", Display: []Projection{EndpointCreateOp, EndpointUpdateOp}},
	{ID: KeyApply, Condition: KeyApplyNeeded, Checkpoint: "key progress", Display: []Projection{KeyCreateOp, KeyRotateOp, KeyUpdateOp}},
	{ID: AuthAfterDeploy, Condition: PostDeployAuthNeeded, Checkpoint: "auth reconciliation", Display: []Projection{AuthManifestOp}},
	{ID: ProjectDelete, Condition: ProjectDeleteNeeded, Checkpoint: "per shell step", Display: []Projection{ProjectDeleteOp}},
	{ID: ResumeWatch, Condition: Always, Checkpoint: "resume progress", Detachable: true},
	{ID: FinalSave, Condition: Always, Checkpoint: "final state and plan"},
	{ID: LocalPurge, Condition: LocalPurgeNeeded},
}

// Sequence returns an independent copy so consumers cannot mutate the contract.
func Sequence() []Phase {
	result := slices.Clone(ordered)
	for i := range result {
		result[i].Display = slices.Clone(result[i].Display)
	}
	return result
}
