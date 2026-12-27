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
	"sort"
	"strings"
	"time"

	"lvx-deploy/internal/authmanifest"
	"lvx-deploy/internal/network"
	"lvx-deploy/internal/staging/readiness"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

// Planner orchestrates the creation of an execution plan by comparing
// desired state (plan) with current state (state) and generating an
// ordered list of operations.
type Planner struct {
	plan  *types.Project
	state *types.Project
	diff  *DiffResult
}

// NewPlanner creates a new planner with the given plan and state projects
func NewPlanner(plan, state *types.Project) *Planner {
	return &Planner{
		plan:  plan,
		state: state,
		diff:  comparePlanToState(plan, state),
	}
}

// BuildOperations creates an ordered list of operations that need to be
// executed to bring the current state in line with the desired plan.
// Operations are ordered to replant dependencies:
//   - CREATE: Network → Service → Endpoint → Key
//   - UPDATE: Network → Service → Endpoint → Key
//   - DELETE: Key → Endpoint → Service → Network (reverse)
func (p *Planner) BuildOperations() []Operation {
	return p.buildOperationOrder()
}

// GetDiff returns the diff result for inspection
func (p *Planner) GetDiff() *DiffResult {
	return p.diff
}

// comparePlanToState analyzes differences between plan and state files
// to determine what components need to be created, updated, or destroyed
func comparePlanToState(plan, state *types.Project) *DiffResult {
	diff := &DiffResult{
		Plan:  plan,
		State: state,
	}

	diff.Project = compareProject(plan, state)
	diff.ProjectStorage = compareProjectStorage(plan, state)
	diff.Credentials = compareCredentials(plan, state)
	diff.Models = compareModels(plan.Assets.Models, state.Assets.StateModels, plan.Assets.Images, state)
	diff.Images = compareImages(plan.Assets.Images, state.Assets.StateImages, state)
	diff.Network = compareNetwork(plan.Network, state.Network)
	diff.Services = compareServices(plan.Services, state.Services)
	diff.Endpoints = compareEndpoints(plan.Endpoints, state.Endpoints)
	extendEndpointDiffForStaleRouting(diff)
	diff.Keys = compareKeys(plan.Keys, state.Keys)
	diff.AuthManifests = compareAuthManifests(plan, state, diff)

	recordSuppressedForwardWork(diff)
	suppressNonDeleteWork(diff)

	return diff
}

func compareAuthManifests(plan, deployed *types.Project, diff *DiffResult) AuthManifestDiff {
	if plan == nil || deployed == nil || deployed.StateProvider.AWS == nil || deployed.StateProvider.AWS.Storage.BucketName == "" {
		return AuthManifestDiff{}
	}
	manifests := authmanifest.Build(*plan, time.Unix(0, 0).UTC())
	if len(manifests) == 0 {
		return AuthManifestDiff{}
	}
	stateByID := make(map[string]types.Service, len(deployed.Services))
	for _, service := range deployed.Services {
		stateByID[service.ID] = service
	}
	pending := make([]string, 0, len(manifests))
	for serviceID, manifest := range manifests {
		service := stateByID[serviceID]
		if !service.State.ReconciledAuthManifest.Matches(authmanifest.Fingerprint(manifest)) {
			pending = append(pending, serviceID)
		}
	}
	sort.Strings(pending)
	return AuthManifestDiff{
		ServiceIDs: pending,
		Standalone: len(pending) > 0 && !diffAlreadySchedulesAuthManifestSync(diff),
	}
}

func diffAlreadySchedulesAuthManifestSync(diff *DiffResult) bool {
	if diff == nil {
		return false
	}
	if len(diff.Services.ToCreate) > 0 ||
		len(diff.Endpoints.ToCreate)+len(diff.Endpoints.ToUpdate)+len(diff.Endpoints.ToRewire)+len(diff.Endpoints.ToDestroy) > 0 ||
		len(diff.Keys.ToCreate)+len(diff.Keys.ToUpdate)+len(diff.Keys.ToRotate)+len(diff.Keys.ToDestroy) > 0 {
		return true
	}
	for i := range diff.Services.ToUpdate {
		service := &diff.Services.ToUpdate[i]
		if service.State.Status != state.ServiceStatusActive ||
			!service.State.ReconciledLogging.UsageEnabledMatches(service.Plan.Logging) {
			return true
		}
	}
	return false
}

// compareProjectStorage determines whether the project S3 staging bucket needs creation.
func compareProjectStorage(plan, state *types.Project) ProjectStorageDiff {
	diff := ProjectStorageDiff{}
	if plan.Provider.AWS == nil {
		return diff
	}
	awsState := state.StateProvider.AWS
	if awsState != nil && projectShellBindingDeleted(awsState) {
		return diff
	}
	if awsState == nil || awsState.Storage.BucketName == "" {
		diff.NeedsBucket = true
	}
	return diff
}

// projectShellBindingDeleted identifies a retained --keep-local-files checkpoint after
// successful project-shell teardown. Account/region stay behind so audit can use
// operator credentials, while every bootstrap identity is cleared. Such a
// checkpoint is terminal review state, not a bootstrapped project missing its
// storage bucket.
func projectShellBindingDeleted(awsState *state.ProviderAWS) bool {
	if awsState == nil || strings.TrimSpace(awsState.AccountID) == "" {
		return false
	}
	return strings.TrimSpace(awsState.BootstrapStackName) == "" &&
		strings.TrimSpace(awsState.BootstrapTemplateVersion) == "" &&
		strings.TrimSpace(awsState.AutomationRoleARN) == "" &&
		len(awsState.OperatorRoleARNs) == 0 &&
		strings.TrimSpace(awsState.SessionRoleARN) == "" &&
		strings.TrimSpace(awsState.SessionInstanceProfileARN) == ""
}

// compareCredentials determines whether project-level Secrets Manager credentials need changes.
func compareCredentials(plan, state *types.Project) CredentialsDiff {
	diff := CredentialsDiff{}
	if plan.Provider.AWS == nil {
		return diff
	}
	diff.DockerHubSecret = compareDockerHubSecret(plan, state)
	diff.HuggingFaceSecret = compareHuggingFaceSecret(plan, state)
	return diff
}

func compareDockerHubSecret(plan, state *types.Project) common.Action {
	if plan.Credentials.DockerHub.OnDeploy == common.ActionDelete {
		if state.StateProvider.AWS != nil &&
			state.StateProvider.AWS.Secrets.DockerHub.CredentialsSecretARN != "" {
			return common.ActionDelete
		}
		return ""
	}

	planHas := plan.Credentials.DockerHub.Configured()
	stateARN := ""
	if state.StateProvider.AWS != nil {
		stateARN = state.StateProvider.AWS.Secrets.DockerHub.CredentialsSecretARN
	}

	switch {
	case planHas && plan.Credentials.DockerHub.OnDeploy == common.ActionCreate:
		// A failed cache reconciliation may have checkpointed the secret while
		// the original credential creation intent is still pending.
		if stateARN != "" {
			return common.ActionUpdate
		}
		return common.ActionCreate
	case planHas && plan.Credentials.DockerHub.OnDeploy == common.ActionUpdate && stateARN != "":
		return common.ActionUpdate
	default:
		return ""
	}
}

func compareHuggingFaceSecret(plan, state *types.Project) common.Action {
	if plan.Credentials.HuggingFace.OnDeploy == common.ActionDelete {
		if state.StateProvider.AWS != nil &&
			state.StateProvider.AWS.Secrets.HuggingFace.CredentialsSecretARN != "" {
			return common.ActionDelete
		}
		return ""
	}

	planHas := plan.Credentials.HuggingFace.Configured()
	stateARN := ""
	if state.StateProvider.AWS != nil {
		stateARN = state.StateProvider.AWS.Secrets.HuggingFace.CredentialsSecretARN
	}

	switch {
	case planHas && plan.Credentials.HuggingFace.OnDeploy == common.ActionCreate && stateARN == "":
		return common.ActionCreate
	case planHas && plan.Credentials.HuggingFace.OnDeploy == common.ActionUpdate && stateARN != "":
		return common.ActionUpdate
	default:
		return ""
	}
}

// compareModels determines which models need to be staged.
// A model is staged if it has no matching state entry or its state status is not READY.
// Models covered by a pending integrated image build are excluded.
// If models need staging, the worker state from the given project's StateProvider is
// inspected to determine whether a staging worker is already running.
func compareModels(planModels []plan.Model, stateModels []state.Model, planImages []plan.Image, projState *types.Project) ModelDiff {
	diff := ModelDiff{}
	var stateImages []state.Image
	if projState != nil {
		stateImages = projState.Assets.StateImages
	}

	stateMap := make(map[string]state.Model)
	for _, sm := range stateModels {
		stateMap[sm.ID] = sm
	}

	for _, pm := range planModels {
		if pm.OnDeploy == common.ActionDelete {
			diff.ToDestroy = append(diff.ToDestroy, pm)
			continue
		}
		if readiness.ModelCoveredByImageBuild(pm, planImages, stateModels, stateImages) {
			continue
		}
		sm, exists := stateMap[pm.ID]
		if exists && sm.Status == state.ModelStatusReady {
			continue
		}
		if pm.OnDeploy == common.ActionCreate || pm.OnDeploy == common.ActionUpdate {
			diff.ToStage = append(diff.ToStage, pm)
			continue
		}
		if exists && sm.Status != state.ModelStatusReady {
			diff.ToStage = append(diff.ToStage, pm)
		}
	}

	if len(diff.ToStage) > 0 {
		if w := modelStagingWorker(projState); w != nil && w.Status == common.StagingWorkerStatusRunning {
			diff.RunningWorker = w
		} else {
			diff.NeedsWorkerCreate = true
		}
	}

	return diff
}

// modelStagingWorker safely extracts the model staging worker snapshot from state.
// Returns nil when the worker snapshot is stale (no non-terminal tasks remain).
func modelStagingWorker(state *types.Project) *common.StagingWorkerSnapshot {
	if state.StateProvider.AWS == nil {
		return nil
	}
	workers := state.StateProvider.AWS.TempEC2Workers
	w := workers.ModelStaging.Worker
	if w == nil {
		return nil
	}
	if !stagingQueueHasActiveWork(&workers.ModelStaging) {
		return nil
	}
	return w
}

// compareImages determines which images need to be built.
func compareImages(planImages []plan.Image, stateImages []state.Image, _ *types.Project) ImageDiff {
	diff := ImageDiff{}

	stateMap := make(map[string]state.Image)
	for _, si := range stateImages {
		stateMap[si.ID] = si
	}

	for _, pi := range planImages {
		if pi.OnDeploy == common.ActionDelete {
			diff.ToDestroy = append(diff.ToDestroy, pi)
			continue
		}
		si, exists := stateMap[pi.ID]
		if exists && si.Status == state.ImageStatusReady {
			if pi.Resolved != nil && si.Build.Destination.Fingerprint != "" &&
				pi.Resolved.Fingerprint != si.Build.Destination.Fingerprint {
				diff.Stale = append(diff.Stale, pi)
				diff.ToBuild = append(diff.ToBuild, pi)
			}
			continue
		}
		if exists && si.Status == state.ImageStatusStale {
			diff.Stale = append(diff.Stale, pi)
		}
		if pi.OnDeploy == common.ActionCreate || pi.OnDeploy == common.ActionUpdate {
			diff.ToBuild = append(diff.ToBuild, pi)
			continue
		}
		if exists && si.Status != state.ImageStatusReady {
			diff.ToBuild = append(diff.ToBuild, pi)
		}
	}

	return diff
}

// stagingQueueHasActiveWork reports whether a queue snapshot has QUEUED or RUNNING tasks.
func stagingQueueHasActiveWork(queue *common.StagingQueue) bool {
	if queue == nil {
		return false
	}
	for _, t := range queue.Tasks {
		switch t.Status {
		case common.StagingTaskStatusQueued, common.StagingTaskStatusRunning:
			return true
		default:
		}
	}
	return false
}

// compareNetwork compares the singleton network between plan and state.
func compareNetwork(planNetwork, stateNetwork *types.Network) NetworkDiff {
	diff := NetworkDiff{}

	if planNetwork == nil {
		return diff
	}

	if planNetwork.Plan.Foundation.OnDeploy == common.ActionDelete {
		if stateNetwork != nil {
			diff.ToDestroy = planNetwork
		}
		return diff
	}

	if planNetwork.Plan.Foundation.OnDeploy == common.ActionUpdate {
		diff.ToUpdate = planNetwork
	}

	foundationDone := stateNetwork != nil && types.NetworkFoundationComplete(stateNetwork)
	edgeDone := stateNetwork != nil && networkEdgeComplete(stateNetwork)

	if foundationDone && network.FoundationZoneExpansionDesiredRuntime(planNetwork, stateNetwork) {
		diff.ToRepairFoundation = planNetwork
	}

	if !foundationDone && planNetwork.Plan.FoundationDesired() {
		if planNetwork.Plan.Foundation.OnDeploy == common.ActionCreate ||
			stateNetwork == nil || stateNetwork.State.Status == "" {
			diff.ToCreateFoundation = planNetwork
		} else if types.FoundationRepairNeededLocal(stateNetwork) {
			diff.ToRepairFoundation = planNetwork
		} else if stateNetwork != nil && stateNetwork.State.Status != "" {
			diff.ToCreateFoundation = planNetwork
		}
	}

	foundationReadyAfterPlan := foundationDone || diff.ToCreateFoundation != nil || diff.ToRepairFoundation != nil
	if foundationReadyAfterPlan && planNetwork.Plan.EdgeDesired() && !edgeDone {
		if planNetwork.Plan.Edge.OnDeploy == common.ActionCreate {
			diff.ToCreateEdge = planNetwork
		} else if stateNetwork != nil || diff.ToCreateFoundation != nil {
			diff.ToCreateEdge = planNetwork
		}
	}

	if planNetwork.Plan.Edge.OnDeploy == common.ActionDelete && edgeDone {
		diff.ToDeleteEdge = planNetwork
	}

	if edgeDone && planNetwork.Plan.Edge.OnDeploy == common.ActionUpdate && planNetwork.Plan.EdgeDesired() {
		diff.ToCreateEdge = planNetwork
	}

	return diff
}

func networkEdgeComplete(network *types.Network) bool {
	return types.NetworkEdgeComplete(network)
}

type deployableDiff[T any] struct {
	toCreate, toUpdate, toDestroy, toRotate []T
}

func compareDeployable[T any](
	planItems, stateItems []T,
	id func(T) string,
	planOnDeploy func(T) common.Action,
	stateActive func(T) bool,
	rotates bool,
) deployableDiff[T] {
	stateMap := make(map[string]T, len(stateItems))
	for _, item := range stateItems {
		stateMap[id(item)] = item
	}

	var out deployableDiff[T]
	for _, planItem := range planItems {
		if planOnDeploy(planItem) == common.ActionDelete {
			out.toDestroy = append(out.toDestroy, planItem)
			continue
		}

		stateItem, exists := stateMap[id(planItem)]
		if !exists {
			if planOnDeploy(planItem) == common.ActionCreate {
				out.toCreate = append(out.toCreate, planItem)
			}
			continue
		}

		switch planOnDeploy(planItem) {
		case common.ActionUpdate:
			out.toUpdate = append(out.toUpdate, planItem)
			continue
		case common.ActionRotate:
			if rotates {
				out.toRotate = append(out.toRotate, planItem)
				continue
			}
		}
		if !stateActive(stateItem) {
			out.toCreate = append(out.toCreate, planItem)
		}
	}
	return out
}

// compareServices compares service components between plan and state
func compareServices(planServices, stateServices []types.Service) ServiceDiff {
	d := compareDeployable(planServices, stateServices,
		func(s types.Service) string { return s.ID },
		func(s types.Service) common.Action { return s.OnDeploy },
		func(s types.Service) bool { return s.State.Status == state.ServiceStatusActive },
		false,
	)
	return ServiceDiff{ToCreate: d.toCreate, ToUpdate: d.toUpdate, ToDestroy: d.toDestroy}
}

// compareEndpoints compares endpoint components between plan and state
func compareEndpoints(planEndpoints, stateEndpoints []types.Endpoint) EndpointDiff {
	d := compareDeployable(planEndpoints, stateEndpoints,
		func(e types.Endpoint) string { return e.ID },
		func(e types.Endpoint) common.Action { return e.OnDeploy },
		func(e types.Endpoint) bool { return e.State.Status == state.EndpointStatusActive },
		false,
	)
	return EndpointDiff{ToCreate: d.toCreate, ToUpdate: d.toUpdate, ToDestroy: d.toDestroy}
}

// compareKeys compares key components between plan and state
func compareKeys(planKeys, stateKeys []types.Key) KeyDiff {
	d := compareDeployable(planKeys, stateKeys,
		func(k types.Key) string { return k.ID },
		func(k types.Key) common.Action { return k.OnDeploy },
		func(k types.Key) bool { return k.State.Status == state.KeyStatusActive },
		true,
	)
	return KeyDiff{
		ToCreate:  d.toCreate,
		ToUpdate:  d.toUpdate,
		ToDestroy: d.toDestroy,
		ToRotate:  d.toRotate,
	}
}
