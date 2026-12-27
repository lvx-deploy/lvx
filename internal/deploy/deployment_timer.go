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

package deploy

import (
	"fmt"
	"slices"
	"time"

	"lvx-deploy/internal/deploy/inflight"
	"lvx-deploy/internal/planner"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/state"
)

// RememberLegacyDeployment captures work from before timing was available.
// Reconciliation can settle a worker before the command classifies the next run.
func (o *Orchestrator) RememberLegacyDeployment(execPlan *planner.ExecutionPlan, work inflight.Report) {
	if o.StateProject.ActiveDeployment == nil && work.Any() {
		o.legacyDeployment = &state.ActiveDeployment{Scope: deploymentScope(execPlan, work)}
	}
}

func (o *Orchestrator) startDeploymentTimer(now time.Time) (time.Time, string, error) {
	var work inflight.Report
	if o.ResumeMode {
		work = inflight.DetectInFlight(o.Project)
	}
	scope := deploymentScope(o.ExecutionPlan, work)
	active := o.StateProject.ActiveDeployment
	if active == nil {
		active = o.legacyDeployment
	}

	if active == nil || !scopeWithin(scope, active.Scope) {
		next := &state.ActiveDeployment{StartedAt: now, Scope: scope}
		if o.ResumeMode {
			// Resume can surface queued dependencies for the same in-flight work.
			next.StartedAt = time.Time{}
			if active != nil {
				next.StartedAt = active.StartedAt
				for _, operation := range active.Scope {
					if !slices.Contains(next.Scope, operation) {
						next.Scope = append(next.Scope, operation)
					}
				}
			}
		}
		active = next
	}
	if active != o.StateProject.ActiveDeployment && len(active.Scope) > 0 {
		if err := o.storeDeploymentTimer(active); err != nil {
			return time.Time{}, "", err
		}
	}

	switch {
	case !active.StartedAt.IsZero():
		return active.StartedAt, "", nil
	case o.ResumeMode:
		return now, "since resuming watch", nil
	default:
		return now, "since retrying deployment", nil
	}
}

func (o *Orchestrator) storeDeploymentTimer(active *state.ActiveDeployment) error {
	previous := o.StateProject.ActiveDeployment
	o.StateProject.ActiveDeployment = active
	if err := o.WriteObservedState(); err != nil {
		o.StateProject.ActiveDeployment = previous
		return fmt.Errorf("failed to checkpoint deployment timer: %w", err)
	}
	return nil
}

// ClearDeploymentTimer retires timing state when reconciliation finds no work.
func (o *Orchestrator) ClearDeploymentTimer() error {
	if o.StateProject.ActiveDeployment == nil {
		return nil
	}
	return o.storeDeploymentTimer(nil)
}

func (o *Orchestrator) checkpointDeploymentCompletion() error {
	active := o.StateProject.ActiveDeployment
	if active != nil && !o.DeployWatchDetached() && !inflight.DetectInFlight(o.Project).Any() {
		remaining, err := o.BuildExecutionPlan(planner.ExecutionPlanOptions{Mode: planner.PlanModeLocal})
		if err != nil {
			return err
		}
		if !remaining.HasPendingWork() {
			o.StateProject.ActiveDeployment = nil
		}
	}
	if err := o.saveProjects(); err != nil {
		o.StateProject.ActiveDeployment = active
		return err
	}
	return nil
}

func scopeWithin(remaining, original []state.DeploymentOperation) bool {
	if len(remaining) == 0 {
		return false
	}
	for _, operation := range remaining {
		if !slices.Contains(original, operation) {
			return false
		}
	}
	return true
}

func deploymentScope(execPlan *planner.ExecutionPlan, work inflight.Report) []state.DeploymentOperation {
	var scope []state.DeploymentOperation
	add := func(kind common.ComponentKind, id string, action common.Action) {
		// An in-place fix can change a create into an update or a repair.
		// Delete and rotate are distinct changes to the same component.
		operation := state.DeploymentOperation{Kind: kind, ID: id, Action: "apply"}
		switch action {
		case common.ActionDelete:
			operation.Action = "delete"
		case common.ActionRotate:
			operation.Action = "rotate"
		}
		if !slices.Contains(scope, operation) {
			scope = append(scope, operation)
		}
	}
	if execPlan != nil {
		needsAuth := false
		for _, op := range execPlan.Operations {
			id := op.ComponentID
			if id == planner.NetworkFoundationRepairComponentID {
				id = planner.NetworkFoundationComponentID
			}
			add(op.ComponentType, id, op.Action)
			switch op.ComponentType {
			case common.ComponentKindService, common.ComponentKindEndpoint, common.ComponentKindKey:
				needsAuth = true
			case common.ComponentKindModel:
				if op.Action == common.ActionStaging {
					add(common.ComponentKindStagingWorker, planner.ModelStagingWorkerComponentID, common.ActionStaging)
				}
			}
		}
		// Replacing the edge can make existing endpoints need new routes
		// after the original plan was built.
		if execPlan.Diff != nil && execPlan.Diff.Plan != nil && execPlan.HasNetworkEdgeCreate() {
			for _, endpoint := range execPlan.Diff.Plan.Endpoints {
				if endpoint.State.AWS != nil && !common.HasOnDeploy(endpoint.OnDeploy) {
					add(common.ComponentKindEndpoint, endpoint.ID, common.ActionUpdate)
					needsAuth = true
				}
			}
		}
		// Auth reconciliation can become a standalone operation after the
		// component change is saved but the manifest write fails.
		if needsAuth {
			add(common.ComponentKindAuthManifest, planner.AuthManifestsComponentID, common.ActionUpdate)
		}
		// A cascade queues the shell until its components finish deleting.
		if execPlan.Diff != nil && execPlan.HasProjectDeletePending() {
			add(common.ComponentKindProject, planner.ProjectComponentID, common.ActionDelete)
		}
	}
	for _, item := range work.ImageBuilds {
		add(common.ComponentKindImage, item.ID, common.ActionStaging)
	}
	for _, item := range work.ModelStaging {
		add(common.ComponentKindModel, item.ID, common.ActionStaging)
	}
	if work.ModelStagingWorkers || len(work.ModelStaging) > 0 {
		add(common.ComponentKindStagingWorker, planner.ModelStagingWorkerComponentID, common.ActionStaging)
	}
	for _, item := range work.ServicesBootstrapping {
		add(common.ComponentKindService, item.ID, common.ActionCreate)
	}
	for _, item := range work.ServicesDeleting {
		add(common.ComponentKindService, item.ID, common.ActionDelete)
	}
	return scope
}
