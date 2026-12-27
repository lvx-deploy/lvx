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
	"context"
	"fmt"
	"lvx-deploy/internal/deploy/deployment"
	"strings"
	"time"

	"lvx-deploy/internal/deploy/pipeline"
	"lvx-deploy/internal/plan"
	"lvx-deploy/internal/planner"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/state"
)

// SimulateDeployPlan walks the execution plan and prints deploy-style progress
// without mutating cloud resources or persisting plan/state files.
//
// Must not call: saveProjects, journal.Record*, reconcileStaging, or any
// provider deploy/delete/sync methods.
func (o *Orchestrator) SimulateDeployPlan(ctx context.Context) error {
	_ = ctx
	if o.ExecutionPlan == nil {
		return fmt.Errorf("execution plan is required for dry run")
	}
	if err := ValidateInferenceExecutionPlan(o.Project, o.ExecutionPlan); err != nil {
		return err
	}
	previousDryRun := o.renderer.DryRun()
	o.renderer.SetDryRun(true)
	defer o.renderer.SetDryRun(previousDryRun)

	o.printDeployCommandHeader(true)
	o.renderer.Header()
	o.renderer.OnDeploymentStart()

	substepsOpts := plan.SubstepsOptions{
		Diff:    o.ExecutionPlan.Diff,
		Verbose: o.renderer.Verbose(),
	}

	var (
		prevStagingGroup    stagingGroupKind
		authSyncAfterNeeded bool
		authSyncedBefore    bool
	)
	operations := make(map[pipeline.ID][]planner.Operation)
	for _, op := range o.ExecutionPlan.Operations {
		if op.Phase == "" {
			return fmt.Errorf("operation %s has no deployment phase", op.ComponentID)
		}
		operations[op.Phase] = append(operations[op.Phase], op)
	}
	finishStaging := func() {
		if prevStagingGroup != stagingGroupNone {
			o.simulateStagingWatchForGroup(prevStagingGroup)
			o.renderer.OnStagingComplete()
			prevStagingGroup = stagingGroupNone
		}
	}
	for _, phase := range pipeline.Sequence() {
		if phase.ID == pipeline.AuthBeforeServices {
			finishStaging()
			if o.shouldSimulateAuthSyncBeforeServices() {
				o.simulateAuthManifestSync()
				authSyncedBefore = true
			}
		}
		for _, op := range operations[phase.ID] {
			group := stagingGroupForOperation(op)
			if prevStagingGroup != stagingGroupNone && group != prevStagingGroup {
				finishStaging()
			}
			if err := o.simulateOperation(op, substepsOpts, &authSyncAfterNeeded); err != nil {
				return err
			}
			prevStagingGroup = group
		}
		delete(operations, phase.ID)
		if phase.ID == pipeline.AuthAfterDeploy {
			finishStaging()
			if (authSyncAfterNeeded && o.shouldSimulateAuthSyncAfterDeploy()) || (!authSyncedBefore && o.authManifestsNeedReconciliation()) {
				o.simulateAuthManifestSync()
			}
		}
	}
	if len(operations) != 0 {
		return fmt.Errorf("execution plan contains an unknown deployment phase")
	}
	finishStaging()

	o.renderer.Footer(false)
	return nil
}

type stagingGroupKind int

const (
	stagingGroupNone stagingGroupKind = iota
	stagingGroupModel
	stagingGroupImage
)

func stagingGroupForOperation(op planner.Operation) stagingGroupKind {
	if op.ComponentType == common.ComponentKindStagingWorker {
		switch op.ComponentID {
		case "model-staging-worker":
			return stagingGroupModel
		}
		return stagingGroupNone
	}
	switch op.ComponentType {
	case common.ComponentKindModel:
		if op.Action != common.ActionDelete {
			return stagingGroupModel
		}
	case common.ComponentKindImage:
		if op.Action != common.ActionDelete {
			return stagingGroupImage
		}
	}
	return stagingGroupNone
}

func (o *Orchestrator) shouldSimulateAuthSyncBeforeServices() bool {
	authAfterDeletes := o.hasKeysNeedingDelete() || o.hasEndpointsNeedingDelete()
	return o.needsPreServiceAuthManifestSync(authAfterDeletes)
}

func (o *Orchestrator) shouldSimulateAuthSyncAfterDeploy() bool {
	if o.ExecutionPlan == nil || o.ExecutionPlan.Diff == nil {
		return false
	}
	diff := o.ExecutionPlan.Diff
	endpointWork := len(diff.Endpoints.ToCreate)+len(diff.Endpoints.ToUpdate) > 0 || o.hasEndpointsNeedingDeploy()
	return endpointWork || o.hasKeysNeedingDeploy() || o.ExecutionPlan.NeedsAuthManifestSync()
}

func (o *Orchestrator) simulateAuthManifestSync() {
	if o.Project == nil {
		return
	}
	manifests := BuildServiceAuthManifests(*o.Project, time.Now().UTC())
	if len(manifests) == 0 {
		return
	}
	o.renderer.OnAuthManifestSync(len(manifests))
	o.renderer.OnAuthManifestSyncComplete()
}

func (o *Orchestrator) simulateOperation(op planner.Operation, opts plan.SubstepsOptions, authSyncAfterNeeded *bool) error {
	substeps := plan.SubstepsForOperation(op, opts)

	switch op.ComponentType {
	case common.ComponentKindNetwork:
		o.simulateNetworkOperation(op, substeps)
	case common.ComponentKindService:
		o.simulateServiceOperation(op, substeps)
	case common.ComponentKindEndpoint:
		if err := o.simulateEndpointOperation(op, substeps, authSyncAfterNeeded); err != nil {
			return err
		}
	case common.ComponentKindKey:
		o.simulateKeyOperation(op, substeps, authSyncAfterNeeded)
	case common.ComponentKindModel:
		o.simulateAssetOperation(op, substeps, "model")
	case common.ComponentKindStagingWorker:
		o.simulateModelStagingWorkerLaunch()
	case common.ComponentKindAuthBinaries:
		if !o.shouldSkipImageBuildWorkerPhase() && o.imageBuildWorkerLaunchEnabled() {
			var architectures []string
			if o.ExecutionPlan != nil && o.ExecutionPlan.Diff != nil {
				var err error
				architectures, err = RequiredLvxAuthArchitectures(o.ExecutionPlan.Diff.Images.ToBuild)
				if err != nil {
					return err
				}
			}
			o.renderer.SimulateLvxAuthUpload(architectures)
		}
	case common.ComponentKindAuthManifest:
		*authSyncAfterNeeded = true
	case common.ComponentKindImage:
		o.simulateAssetOperation(op, substeps, "image")
	case common.ComponentKindCredentials:
		o.simulateCredentialsOperation(op, substeps)
	case common.ComponentKindProject:
		o.simulateProjectShellDelete(substeps)
	default:
		o.simulateGenericOperation(op, substeps)
	}
	return nil
}

func (o *Orchestrator) simulateNetworkOperation(op planner.Operation, substeps []plan.OperationSubstep) {
	name := op.ComponentName
	if name == "" {
		name = "network"
	}

	switch op.Action {
	case common.ActionDelete:
		if op.ComponentID == planner.NetworkEdgeComponentID {
			o.renderer.OnNetworkEdgeDeleteStart(name)
			for _, step := range substeps {
				o.renderer.SimulateNetworkStep(step.Key, step.Display)
			}
			o.renderer.OnNetworkEdgeDeleteComplete()
			return
		}
		o.renderer.OnDeleteStart(name)
		for _, step := range substeps {
			o.renderer.SimulateNetworkStep(step.Key, step.Display)
		}
		o.renderer.OnDeleteSuccess(name)
	default:
		switch op.ComponentID {
		case planner.NetworkFoundationComponentID, planner.NetworkFoundationRepairComponentID:
			o.renderer.OnDeployStart(op.Action)
			for _, step := range substeps {
				o.renderer.SimulateNetworkStep(step.Key, step.Display)
			}
			o.renderer.OnNetworkFoundationComplete(op.Action)
		case planner.NetworkEdgeComponentID:
			o.renderer.OnNetworkEdgeStart(op.Action)
			for _, step := range substeps {
				o.renderer.SimulateNetworkStep(step.Key, step.Display)
			}
			o.renderer.OnDeploySuccess(op.Action)
		default:
			o.renderer.OnDeployStart(op.Action)
			for _, step := range substeps {
				o.renderer.SimulateNetworkStep(step.Key, step.Display)
			}
			o.renderer.OnNetworkFoundationComplete(op.Action)
			o.renderer.OnNetworkEdgeStart(op.Action)
			o.renderer.OnDeploySuccess(op.Action)
		}
	}
}

func (o *Orchestrator) simulateServiceOperation(op planner.Operation, substeps []plan.OperationSubstep) {
	srv, _ := op.Component.(types.Service)
	name := op.ComponentName
	if srv.ID != "" {
		name = srv.DisplayName()
	}
	stepLabel := o.serviceSubstepLabel(name, op.Action)

	switch op.Action {
	case common.ActionDelete:
		o.renderer.OnServiceDeleteStart(name, srv.ID)
		for _, step := range substeps {
			o.renderer.SimulateServiceStep(stepLabel, step.Key, step.Display)
		}
		o.renderer.OnServiceDeleteSuccess(name)
	default:
		o.renderer.OnServiceDeployStart(name, srv.ID, op.Action)
		for _, step := range substeps {
			o.renderer.SimulateServiceStep(stepLabel, step.Key, step.Display)
		}
		o.renderer.OnServiceDeploySuccess(name, serviceDeploySuccessInfo(srv), op.Action)
	}
}

func (o *Orchestrator) serviceSubstepLabel(serviceName string, action common.Action) string {
	switch action {
	case common.ActionDelete:
		if len(o.collectDeletingServices()) > 1 {
			return serviceName
		}
	default:
		if o.labelServiceProvisionSubsteps() {
			return serviceName
		}
	}
	return ""
}

func (o *Orchestrator) simulateEndpointOperation(op planner.Operation, substeps []plan.OperationSubstep, authSyncAfterNeeded *bool) error {
	endpoint, ok := op.Component.(types.Endpoint)
	if !ok {
		o.simulateGenericSubsteps(substeps, op.ComponentType)
		return nil
	}
	name := endpoint.DisplayName()

	switch op.Action {
	case common.ActionDelete:
		o.renderer.OnEndpointDeleteStart(name, endpoint.ID)
		for _, step := range substeps {
			if step.Key == "" {
				o.renderer.SimulateGenericStep(step.Key, step.Display)
				continue
			}
			o.renderer.SimulateEndpointStep(step.Key, step.Display)
		}
		o.renderer.OnEndpointDeleteSuccess(name)
		return nil
	}

	o.renderer.OnEndpointDeployStart(name, endpoint.ID, op.Action)
	for _, step := range substeps {
		if step.Key == "" {
			o.renderer.SimulateGenericStep(step.Key, step.Display)
			continue
		}
		o.renderer.SimulateEndpointStep(step.Key, step.Display)
	}

	if o.endpointWouldWaitAfterDeploy(endpoint) {
		waitingOn := endpoint.State.WaitingOn
		if waitingOn == "" {
			waitingOn = state.EndpointWaitingOnDNSValidation
		}
		o.renderer.OnEndpointWaiting(name, &EndpointDeployment{WaitingOn: waitingOn})
		o.renderer.TrackPendingEndpoint(deployment.PendingEndpointAction{
			Name:      name,
			WaitingOn: waitingOn,
		})
		*authSyncAfterNeeded = true
		return nil
	}

	o.renderer.OnEndpointDeploySuccess(name, o.endpointDeploySuccessInfo(endpoint, endpointAWSURL(endpoint)), op.Action)
	*authSyncAfterNeeded = true
	return nil
}

func (o *Orchestrator) endpointWouldWaitAfterDeploy(endpoint types.Endpoint) bool {
	if strings.TrimSpace(endpoint.Plan.Hostname) == "" {
		return false
	}
	if endpoint.State.Status == state.EndpointStatusActive {
		return false
	}
	return true
}

func (o *Orchestrator) simulateKeyOperation(op planner.Operation, substeps []plan.OperationSubstep, authSyncAfterNeeded *bool) {
	key, ok := op.Component.(types.Key)
	if !ok {
		o.simulateGenericSubsteps(substeps, op.ComponentType)
		return
	}
	name := key.DisplayName()

	switch op.Action {
	case common.ActionDelete:
		o.renderer.OnKeyDeleteStart(name, key.ID)
		for _, step := range substeps {
			if step.Key == "" {
				o.renderer.SimulateGenericStep(step.Key, step.Display)
				continue
			}
			o.renderer.SimulateKeyStep(step.Key, step.Display)
		}
		o.renderer.OnKeyDeleteSuccess(name)
		return
	case common.ActionRotate:
		if reason, deferKey := o.keyDeferReason(key); deferKey {
			o.deferKeyDeploy(key, reason)
			return
		}
		o.renderer.OnKeyRotateStart(name, key.ID)
	case common.ActionUpdate:
		o.renderer.OnKeyDeployStart(name, key.ID)
	case common.ActionCreate:
		if reason, deferKey := o.keyDeferReason(key); deferKey {
			o.deferKeyDeploy(key, reason)
			return
		}
		o.renderer.OnKeyDeployStart(name, key.ID)
	}

	for _, step := range substeps {
		if step.Key == "" {
			o.renderer.SimulateGenericStep(step.Key, step.Display)
			continue
		}
		o.renderer.SimulateKeyStep(step.Key, step.Display)
	}
	o.renderer.OnKeyDeploySuccess(o.keyDeploySuccessInfo(key, ""))
	*authSyncAfterNeeded = true
}

func (o *Orchestrator) simulateAssetOperation(op planner.Operation, substeps []plan.OperationSubstep, kind string) {
	switch op.Action {
	case common.ActionDelete:
		o.simulateAssetDelete(op, substeps, kind)
	default:
		// Image build steps print under Building images, after sidecar binaries
		// are staged - the same order as EnsureImageBuilds.
		if kind == "image" && o.imageBuildPreviewCovers(op.ComponentID) {
			return
		}
		for _, step := range substeps {
			o.renderer.SimulateGenericStep(step.Key, step.Display)
		}
	}
}

func (o *Orchestrator) imageBuildPreviewCovers(imageID string) bool {
	if o == nil || o.ExecutionPlan == nil || o.ExecutionPlan.Diff == nil {
		return false
	}
	for _, img := range o.ExecutionPlan.Diff.Images.ToBuild {
		if img.ID == imageID {
			return true
		}
	}
	return false
}

func (o *Orchestrator) simulateCredentialsOperation(op planner.Operation, substeps []plan.OperationSubstep) {
	switch op.ComponentID {
	case planner.DockerHubCredentialsComponentID:
		if op.Action == common.ActionDelete {
			o.renderer.OnDockerHubCredentialsDeleteStart()
			o.simulateGenericSubsteps(substeps, op.ComponentType)
			o.renderer.OnDockerHubCredentialsDeleteComplete()
			return
		}
		o.renderer.OnDockerHubCredentialsDeployStart()
		o.simulateGenericSubsteps(substeps, op.ComponentType)
		o.renderer.OnDockerHubCredentialsDeployComplete()
	case planner.HuggingFaceCredentialsComponentID:
		if op.Action == common.ActionDelete {
			o.renderer.OnHuggingFaceCredentialsDeleteStart()
			o.simulateGenericSubsteps(substeps, op.ComponentType)
			o.renderer.OnHuggingFaceCredentialsDeleteComplete()
			return
		}
		o.renderer.OnHuggingFaceCredentialsDeployStart()
		o.simulateGenericSubsteps(substeps, op.ComponentType)
		o.renderer.OnHuggingFaceCredentialsDeployComplete()
	default:
		o.simulateGenericSubsteps(substeps, op.ComponentType)
	}
}

func (o *Orchestrator) simulateAssetDelete(op planner.Operation, substeps []plan.OperationSubstep, kind string) {
	name := op.ComponentName
	id := op.ComponentID
	switch kind {
	case "model":
		o.renderer.OnModelDeleteStart(name, id)
		for _, step := range substeps {
			o.renderer.SimulateModelStep(step.Key, step.Display)
		}
		o.renderer.OnModelDeleteSuccess(name, id)
	case "image":
		o.renderer.OnImageDeleteStart(name, id)
		for _, step := range substeps {
			o.renderer.SimulateImageStep(step.Key, step.Display)
		}
		o.renderer.OnImageDeleteSuccess(name)
	}
}

func (o *Orchestrator) simulateGenericOperation(op planner.Operation, substeps []plan.OperationSubstep) {
	_ = op
	o.simulateGenericSubsteps(substeps, op.ComponentType)
}

func (o *Orchestrator) simulateGenericSubsteps(substeps []plan.OperationSubstep, _ common.ComponentKind) {
	for _, step := range substeps {
		o.renderer.SimulateGenericStep(step.Key, step.Display)
	}
}

func (o *Orchestrator) simulateProjectShellDelete(substeps []plan.OperationSubstep) {
	o.renderer.OnProjectShellDeleteStart()
	for _, step := range substeps {
		o.renderer.SimulateGenericStep(step.Key, step.Display)
	}
	o.renderer.OnProjectShellDeleteSuccess()
}
