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

package inflight

import (
	"lvx-deploy/internal/planner"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
)

// SessionKind classifies how lvx deploy should treat a session (apply, resume, or block).
type SessionKind int

const (
	// SessionApply is a normal deploy: plan output, confirm, full DeployPlan.
	SessionApply SessionKind = iota
	// SessionResume reconciles and watches existing in-flight work only.
	SessionResume
	// SessionBlocked rejects new plan intent while deploy work is already in progress.
	SessionBlocked
)

// ClassifyDeploySession decides apply vs resume vs blocked from the execution plan and
// in-flight state snapshot.
func ClassifyDeploySession(execPlan *planner.ExecutionPlan, inFlight Report, project *types.Project) SessionKind {
	if !inFlight.Any() {
		return SessionApply
	}
	if CascadeServiceDeleteResume(execPlan, inFlight, project) {
		return SessionResume
	}
	if HasNewIntentBeyondInFlight(execPlan, inFlight, project) {
		return SessionBlocked
	}
	// A delete of the in-flight image must run the full deploy so the worker
	// is terminated. Resume would only watch the build.
	if deletesInFlightImage(execPlan, inFlight) {
		return SessionApply
	}
	return SessionResume
}

// CascadeServiceDeleteResume permits watching service deletions while the
// remainder of a project cascade stays queued. The caller must execute only
// those in-flight service deletions, not the deferred operations.
func CascadeServiceDeleteResume(execPlan *planner.ExecutionPlan, inFlight Report, project *types.Project) bool {
	if execPlan == nil || project == nil || project.OnDeploy != common.ActionDelete ||
		len(inFlight.ServicesDeleting) == 0 || len(inFlight.ServicesBootstrapping) != 0 ||
		len(inFlight.ImageBuilds) != 0 || len(inFlight.ModelStaging) != 0 || inFlight.ModelStagingWorkers {
		return false
	}
	// The service delete phase reads plan intent directly, including any
	// components omitted from the operation projection. Do not let it start
	// an unrelated service deletion during this watch-only session.
	for _, service := range project.Services {
		if !common.HasOnDeploy(service.OnDeploy) {
			continue
		}
		if service.OnDeploy != common.ActionDelete || !inFlight.containsDeletingService(service.ID) {
			return false
		}
	}
	seen := make(map[string]bool, len(inFlight.ServicesDeleting))
	projectDelete := false
	for _, op := range execPlan.Operations {
		if op.Action != common.ActionDelete {
			return false
		}
		switch op.ComponentType {
		case common.ComponentKindService:
			if !inFlight.containsDeletingService(op.ComponentID) {
				return false
			}
			seen[op.ComponentID] = true
		case common.ComponentKindProject:
			projectDelete = true
		case common.ComponentKindNetwork, common.ComponentKindImage, common.ComponentKindModel:
		default:
			return false
		}
	}
	return projectDelete && len(seen) == len(inFlight.ServicesDeleting)
}

func deletesInFlightImage(execPlan *planner.ExecutionPlan, inFlight Report) bool {
	if execPlan == nil {
		return false
	}
	for _, op := range execPlan.Operations {
		if op.Action == common.ActionDelete &&
			op.ComponentType == common.ComponentKindImage &&
			inFlight.containsImage(op.ComponentID) {
			return true
		}
	}
	return false
}

// HasNewIntentBeyondInFlight reports whether execPlan includes operations other than
// safe resume work for the given in-flight report.
func HasNewIntentBeyondInFlight(execPlan *planner.ExecutionPlan, inFlight Report, project *types.Project) bool {
	if !inFlight.Any() {
		return false
	}
	if execPlan == nil {
		return false
	}
	for _, op := range execPlan.Operations {
		if operationAllowedDuringInFlight(op, inFlight, project) {
			continue
		}
		if operationDeferredDuringInFlight(op, inFlight, project) {
			continue
		}
		return true
	}
	return false
}

func operationAllowedDuringInFlight(op planner.Operation, inFlight Report, project *types.Project) bool {
	if op.Action == common.ActionDelete {
		switch op.ComponentType {
		case common.ComponentKindImage:
			return inFlight.containsImage(op.ComponentID)
		case common.ComponentKindService:
			return inFlight.containsDeletingService(op.ComponentID)
		default:
			return false
		}
	}

	switch op.ComponentType {
	case common.ComponentKindAuthBinaries:
		// This prerequisite is derived from image builds, not independent intent.
		// Each image operation is still checked for allowed or deferred work.
		return op.Action == common.ActionStaging && op.ComponentID == planner.LvxAuthBinariesComponentID

	case common.ComponentKindImage:
		return op.Action == common.ActionStaging && inFlight.containsImage(op.ComponentID)

	case common.ComponentKindModel:
		return op.Action == common.ActionStaging && inFlight.containsModel(op.ComponentID)

	case common.ComponentKindStagingWorker:
		return op.Action == common.ActionStaging && inFlight.modelStagingActive()

	case common.ComponentKindService:
		if op.Action != common.ActionCreate && op.Action != common.ActionUpdate {
			return false
		}
		if !inFlight.containsBootstrappingService(op.ComponentID) {
			return false
		}
		// An UPDATE against a service whose initial CREATE is still bootstrapping
		// is new intent, not resume work. Initial creates have no successfully
		// reconciled scaling snapshot yet; allowing the UPDATE as a resume would
		// finalize the create and clear the user's newer intent without applying
		// it. A genuine update resume retains the previous successful snapshot.
		if op.Action == common.ActionUpdate && serviceInitialCreateInFlight(project, op.ComponentID) {
			return false
		}
		return true

	case common.ComponentKindNetwork:
		if op.Action == common.ActionRepair &&
			op.ComponentID == planner.NetworkFoundationRepairComponentID {
			return true
		}
		return false

	default:
		return false
	}
}

func serviceInitialCreateInFlight(project *types.Project, id string) bool {
	if project == nil {
		return false
	}
	for _, service := range project.Services {
		if service.ID == id {
			return service.State.ReconciledScaling == nil
		}
	}
	return false
}

func (r Report) containsImage(id string) bool {
	for _, item := range r.ImageBuilds {
		if item.ID == id {
			return true
		}
	}
	return false
}

func (r Report) containsModel(id string) bool {
	for _, item := range r.ModelStaging {
		if item.ID == id {
			return true
		}
	}
	return false
}

func (r Report) containsBootstrappingService(id string) bool {
	for _, item := range r.ServicesBootstrapping {
		if item.ID == id {
			return true
		}
	}
	return false
}

func (r Report) containsDeletingService(id string) bool {
	for _, item := range r.ServicesDeleting {
		if item.ID == id {
			return true
		}
	}
	return false
}

func (r Report) modelStagingActive() bool {
	return r.ModelStagingWorkers || len(r.ModelStaging) > 0
}
