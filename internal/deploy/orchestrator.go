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
	"bufio"
	"context"
	"errors"
	"fmt"
	"lvx-deploy/internal/deploy/deployment"
	"lvx-deploy/internal/deploy/pipeline"
	"lvx-deploy/internal/deploy/render"
	"os"
	"strings"
	"time"

	"lvx-deploy/internal/assets"
	"lvx-deploy/internal/clioutput"
	"lvx-deploy/internal/defaults"
	"lvx-deploy/internal/deploy/inflight"
	"lvx-deploy/internal/instance"
	"lvx-deploy/internal/planner"
	"lvx-deploy/internal/planstate"
	"lvx-deploy/internal/repository"
	"lvx-deploy/internal/servicescaling"
	"lvx-deploy/internal/staging/readiness"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
	"lvx-deploy/internal/version"
)

// Orchestrator coordinates deployment across cloud providers.
type Orchestrator struct {
	workspace    *deploymentWorkspace
	Project      *types.Project
	StateProject *state.Project
	Providers    map[common.Provider]CloudProvider
	journal      *JournalWriter
	renderer     DeployRenderer

	// DocumentHeaderContinued is true when plan output preceded deploy (skips duplicate deploy header).
	// command header when plan or other output already ran in the same invocation.
	DocumentHeaderContinued bool

	// ServiceWaitPolicy controls bootstrap watch after provision and ASG teardown
	// watch during service delete (--wait-services / --no-wait-services).
	ServiceWaitPolicy ServiceWaitPolicy

	// ExecutionPlan is the confirmed deploy plan; when set, deploy only runs planned operations.
	ExecutionPlan *planner.ExecutionPlan

	// KeepLocal preserves lvx-plan.yaml and lvx-state.yaml after a successful project shell delete.
	KeepLocal bool

	// ResumeMode skips launching duplicate staging/build workers and runs watch-only
	// paths for work already in flight (lvx deploy after detach).
	ResumeMode bool

	legacyDeployment *state.ActiveDeployment

	// deployCtxOverride continues deploy after Ctrl+C detach left the signal context canceled.
	deployCtxOverride context.Context
}

// OrchestratorOption configures deployment dependencies.
type OrchestratorOption func(*Orchestrator)

// WithRepository supplies the repository owned by the CLI mutation session.
func WithRepository(repo repository.Repository) OrchestratorOption {
	return func(o *Orchestrator) { o.workspace.repository = repo }
}

func (o *Orchestrator) projectRepository() repository.Repository {
	return o.workspace.repository
}

// NewOrchestrator creates a new deployment orchestrator.
func NewOrchestrator(planProj *plan.Project, stateProj *state.Project, opts ...OrchestratorOption) (*Orchestrator, error) {
	inputState := cloneObservedProject(*stateProj)
	initializeObservedIdentity(&inputState, *planProj)
	merged, err := repository.MergeProjects(cloneDesiredProject(*planProj), inputState)
	if err != nil {
		return nil, err
	}
	// The observed assets are owned by the state project. The merged view is
	// independently derived, so provider or presentation code cannot mutate
	// observed assets by retaining a reference to that view.
	merged.StateProvider = cloneObservedProvider(inputState.Provider)
	merged.Assets.StateModels = cloneObservedModels(inputState.Models)
	merged.Assets.StateImages = cloneObservedImages(inputState.Images)
	if merged.Network != nil {
		*merged.Network = networkProviderSnapshot(*merged.Network)
	}
	for i := range merged.Services {
		merged.Services[i] = serviceProviderSnapshot(merged.Services[i])
	}
	for i := range merged.Endpoints {
		merged.Endpoints[i].State = cloneEndpointState(merged.Endpoints[i].State)
	}
	for i := range merged.Keys {
		merged.Keys[i].State = cloneKeyState(merged.Keys[i].State)
	}
	workspace := &deploymentWorkspace{desired: cloneDesiredProject(repository.PlanFromRuntime(merged)), observed: &inputState, repository: repository.New()}
	sp := workspace.observed

	o := &Orchestrator{
		workspace:    workspace,
		Project:      &merged,
		StateProject: sp,
		Providers:    make(map[common.Provider]CloudProvider),
		journal:      NewJournalWriter(sp),
		renderer:     render.NewRenderer(),
	}
	for _, opt := range opts {
		opt(o)
	}
	if o.workspace.repository == nil {
		return nil, fmt.Errorf("deployment repository is required")
	}
	return o, nil
}

// RefreshMergedProject rebuilds the provider-facing view from desired plan and
// current observed state. Providers retain Project, so refresh it in place.
func (o *Orchestrator) RefreshMergedProject(desired plan.Project) error {
	observed := cloneObservedProject(*o.StateProject)
	merged, err := repository.MergeProjects(cloneDesiredProject(desired), observed)
	if err != nil {
		return err
	}
	merged.StateProvider = cloneObservedProvider(observed.Provider)
	merged.Assets.StateModels = cloneObservedModels(observed.Models)
	merged.Assets.StateImages = cloneObservedImages(observed.Images)
	if merged.Network != nil {
		*merged.Network = networkProviderSnapshot(*merged.Network)
	}
	for i := range merged.Services {
		merged.Services[i] = serviceProviderSnapshot(merged.Services[i])
	}
	for i := range merged.Endpoints {
		merged.Endpoints[i].State = cloneEndpointState(merged.Endpoints[i].State)
	}
	for i := range merged.Keys {
		merged.Keys[i].State = cloneKeyState(merged.Keys[i].State)
	}
	if o.Project == nil {
		o.Project = &merged
	} else {
		merged.ModelStagingWorkerType = o.Project.ModelStagingWorkerType
		merged.ModelStagingWorkerVCPUs = o.Project.ModelStagingWorkerVCPUs
		*o.Project = merged
	}
	if o.workspace != nil {
		o.workspace.desired = cloneDesiredProject(repository.PlanFromRuntime(merged))
	}
	return nil
}

// RegisterProvider registers a cloud provider for use by the orchestrator.
func (o *Orchestrator) RegisterProvider(providerType common.Provider, provider CloudProvider) {
	o.Providers[providerType] = provider
}

// SetRenderer replaces the deploy UI renderer (e.g. to share styles with the context presenter).
func (o *Orchestrator) SetRenderer(r DeployRenderer) {
	if r != nil {
		o.renderer = r
	}
}

// DeployWatchDetached reports whether the user detached from staging, image
// build, service bootstrap, or service deletion watch.
func (o *Orchestrator) DeployWatchDetached() bool {
	if o == nil || o.renderer == nil {
		return false
	}
	return o.renderer.DeployWatchDetached()
}

// DeployPlan executes the deployment plan.
func (o *Orchestrator) DeployPlan(ctx context.Context) error {
	if o.ExecutionPlan == nil {
		var err error
		o.ExecutionPlan, err = o.BuildExecutionPlan(planner.ExecutionPlanOptions{
			Mode: planner.PlanModeLocal,
		})
		if err != nil {
			return fmt.Errorf("failed to build execution plan: %w", err)
		}
	}
	if err := ValidateInferenceExecutionPlan(o.Project, o.ExecutionPlan); err != nil {
		return err
	}
	startedAt, elapsedQualifier, err := o.startDeploymentTimer(time.Now().UTC())
	if err != nil {
		return err
	}
	if o.ResumeMode && inflight.CascadeServiceDeleteResume(o.ExecutionPlan, inflight.DetectInFlight(o.Project), o.Project) {
		// Resume only the existing service deletions. The remaining cascade
		// requires a fresh apply session, which displays its plan and confirms it.
		o.renderer.SetFirstPhaseAfterSession(true)
		o.renderer.StartDeployment(startedAt, elapsedQualifier)
		if err := o.runServiceDeletePhase(ctx); err != nil {
			return err
		}
		if err := o.saveProjects(); err != nil {
			return fmt.Errorf("failed to persist service deletion progress: %w", err)
		}
		if !o.finishAfterWatchDetach() {
			clioutput.InfoNotice(ctx, "Service deletion has settled. Run `lvx deploy` again to review and complete the remaining project teardown.")
			o.renderer.Footer(true)
		}
		return nil
	}
	if err := o.reserveEndpointCutovers(); err != nil {
		return err
	}

	if !o.ResumeMode {
		o.printDeployCommandHeader(false)
		o.renderer.OnDeploymentStart()
	} else {
		o.renderer.SetFirstPhaseAfterSession(true)
	}
	o.renderer.StartDeployment(startedAt, elapsedQualifier)

	var authSyncAfterDeletes, authSyncAfterDeploy bool
	for _, phase := range pipeline.Sequence() {
		applicable, err := o.phaseApplicable(phase.Condition, authSyncAfterDeletes, authSyncAfterDeploy)
		if err != nil {
			return err
		}
		if !applicable {
			continue
		}
		switch phase.ID {
		case pipeline.Reconcile:
			// Reconcile any in-progress staging from previous runs.
			if err := o.reconcileStaging(ctx); err != nil {
				return fmt.Errorf("failed to reconcile staging state: %w", err)
			}
			if err := o.saveProjects(); err != nil {
				return fmt.Errorf("failed to persist reconciled staging state: %w", err)
			}
		case pipeline.Foundation:
			if err := o.deployNetworkFoundation(ctx); err != nil {
				return err
			}
			if err := o.saveProjects(); err != nil {
				return fmt.Errorf("failed to persist network foundation progress: %w", err)
			}

		case pipeline.EdgeDeleteEarly:
			// Edge delete before edge create in the same deploy; otherwise defer until after
			// endpoint/service deletes (planner DELETE order: Endpoint → Service → Network).
			if err := o.deleteNetworkEdge(ctx); err != nil {
				return err
			}
			if err := o.saveProjects(); err != nil {
				return fmt.Errorf("failed to persist network edge delete progress: %w", err)
			}

		case pipeline.Storage:
			if err := o.deployProjectStorage(ctx); err != nil {
				return err
			}
			if err := o.saveProjects(); err != nil {
				return fmt.Errorf("failed to persist project storage state: %w", err)
			}

		case pipeline.Credentials:
			if err := o.deployProjectCredentials(ctx); err != nil {
				return err
			}
			if err := o.saveProjects(); err != nil {
				return fmt.Errorf("failed to persist project credentials state: %w", err)
			}

		case pipeline.ModelWorkers:
			if err := o.deployStagingWorkers(ctx); err != nil {
				return err
			}
			if err := o.saveProjects(); err != nil {
				return fmt.Errorf("failed to persist staging worker state: %w", err)
			}

		case pipeline.ModelWatch:
			if err := o.deployModelStaging(ctx); err != nil {
				return err
			}
			ctx = o.deployCtx(ctx)
			if err := o.saveProjects(); err != nil {
				return fmt.Errorf("failed to persist model staging state: %w", err)
			}
			if o.finishAfterWatchDetach() {
				return nil
			}

		case pipeline.ImageDeleteEarly:
			if err := o.deleteImagesBeforeBuild(ctx); err != nil {
				return err
			}

		case pipeline.ImageWorkers:
			if err := o.deployImageBuildWorkers(ctx); err != nil {
				return err
			}
			if err := o.saveProjects(); err != nil {
				return fmt.Errorf("failed to persist image build worker state: %w", err)
			}

		case pipeline.ImageWatch:
			result, err := o.deployImageBuildWatch(ctx)
			if err != nil {
				return err
			}
			ctx = o.deployCtx(ctx)
			if err := o.persistImageBuildWatchResult(result); err != nil {
				return err
			}
			if o.finishAfterWatchDetach() {
				return nil
			}

		case pipeline.EdgeApply:
			if err := o.deployNetworkEdge(ctx); err != nil {
				return err
			}
			if err := o.saveProjects(); err != nil {
				return fmt.Errorf("failed to persist network edge progress: %w", err)
			}

		case pipeline.KeyDelete:
			// Endpoint deletes must run before service teardown (planner: Key → Endpoint → Service).
			if err := o.deleteKeys(ctx); err != nil {
				return err
			}
			if err := o.saveProjects(); err != nil {
				return fmt.Errorf("failed to persist key deletion progress: %w", err)
			}
			authSyncAfterDeletes = true

		case pipeline.EndpointDelete:
			if err := o.deleteEndpoints(ctx); err != nil {
				return err
			}
			if err := o.saveProjects(); err != nil {
				return fmt.Errorf("failed to persist endpoint deletion progress: %w", err)
			}
			authSyncAfterDeletes = true

		case pipeline.AuthBeforeServices:
			// Auth manifests must exist before service instances boot lvx-auth. Sync after
			// key/endpoint deletes, and again before service create/update (service-only
			// deploys never hit the post-endpoint/key sync path).
			if err := o.syncAuthManifests(ctx); err != nil {
				return err
			}

		case pipeline.EndpointRewire:
			if err := o.deployEndpointRoutingInfra(ctx); err != nil {
				return err
			}
			if err := o.saveProjects(); err != nil {
				return fmt.Errorf("failed to persist endpoint routing progress: %w", err)
			}

		case pipeline.Services:
			if err := o.deployServices(ctx); err != nil {
				return err
			}
			ctx = o.deployCtx(ctx)
			if err := o.saveProjects(); err != nil {
				return fmt.Errorf("failed to persist service deployment progress: %w", err)
			}
			if o.finishAfterWatchDetach() {
				return nil
			}

		case pipeline.ModelDelete:
			if err := o.deleteModels(ctx); err != nil {
				return err
			}

		case pipeline.ImageDelete:
			if err := o.deleteImages(ctx, nil); err != nil {
				return err
			}

		case pipeline.EdgeDeleteLate:
			if err := o.deleteNetworkEdge(ctx); err != nil {
				return err
			}
			if err := o.saveProjects(); err != nil {
				return fmt.Errorf("failed to persist network edge delete progress: %w", err)
			}

		case pipeline.FoundationDelete:
			// A full foundation delete must run after service and asset teardown. Service
			// ENIs remain attached to their security groups until the service delete phase
			// finishes, so deleting the network in the early foundation create/repair slot
			// fails with DependencyViolation during cascade teardown.
			if err := o.deployNetworkFoundation(ctx); err != nil {
				return err
			}
			if err := o.saveProjects(); err != nil {
				return fmt.Errorf("failed to persist network foundation delete progress: %w", err)
			}

		case pipeline.EndpointApply:
			if err := o.deployEndpoints(ctx); err != nil {
				return err
			}
			if err := o.saveProjects(); err != nil {
				return fmt.Errorf("failed to persist endpoint deployment progress: %w", err)
			}
			authSyncAfterDeploy = true

		case pipeline.KeyApply:
			if err := o.deployKeys(ctx); err != nil {
				return err
			}
			if err := o.saveProjects(); err != nil {
				return fmt.Errorf("failed to persist key deployment progress: %w", err)
			}
			authSyncAfterDeploy = true

		case pipeline.AuthAfterDeploy:
			if err := o.syncAuthManifests(ctx); err != nil {
				return err
			}

		case pipeline.ProjectDelete:
			if err := o.deleteProjectShell(ctx); err != nil {
				return err
			}

		case pipeline.ResumeWatch:
			if err := o.finishResumeInFlight(ctx); err != nil {
				return err
			}
			ctx = o.deployCtx(ctx)
		case pipeline.FinalSave:
			if err := o.checkpointDeploymentCompletion(); err != nil {
				return fmt.Errorf("failed to save deployment state: %w", err)
			}
		case pipeline.LocalPurge:
			if err := o.projectRepository().PurgeLocalProjectFiles(); err != nil {
				return fmt.Errorf("failed to purge local project files: %w", err)
			}
			o.renderer.OnProjectLocalPurged()

		default:
			return fmt.Errorf("unbound deployment phase %q", phase.ID)
		}
	}

	o.renderer.Footer(inflight.DetectInFlight(o.Project).Any())
	return nil
}

// deployProjectStorage ensures the project-scoped S3 staging bucket exists before staging.
// It is idempotent: if the bucket is already recorded in state, it is a no-op.
func (o *Orchestrator) deployProjectStorage(ctx context.Context) error {
	if o.StateProject.Provider.AWS != nil && o.StateProject.Provider.AWS.Storage.BucketName != "" {
		return nil
	}
	provider, ok := o.Providers[common.ProviderAWS]
	if !ok {
		return fmt.Errorf("AWS provider not initialized for project storage")
	}

	storage, err := requireCapability[ProjectStorageProvider](provider, "project storage")
	if err != nil {
		return err
	}
	o.renderer.OnProjectStorageDeployStart()
	bucketName, accountID, err := storage.EnsureProjectStagingBucket(ctx)
	if err != nil {
		return fmt.Errorf("failed to ensure project staging bucket: %w", err)
	}
	if bucketName == "" {
		return fmt.Errorf("provider returned an empty project staging bucket")
	}

	region := ""
	if o.Project != nil && o.Project.Provider.AWS != nil {
		region = o.Project.Provider.AWS.Region
	}
	o.recordProjectStorage(bucketName, accountID, region, time.Now().UTC())
	o.renderer.OnProjectStorageDeployComplete()
	return nil
}

// deployProjectCredentials ensures project-level Secrets Manager credentials exist or are removed.
func (o *Orchestrator) deployProjectCredentials(ctx context.Context) error {
	credentialsWork := dockerHubCredentialsDeployNeeded(o.Project) ||
		huggingFaceCredentialsDeployNeeded(o.Project) ||
		dockerHubCredentialsDeletePending(o.Project) ||
		huggingFaceCredentialsDeletePending(o.Project)
	if !credentialsWork {
		return nil
	}

	provider, ok := o.Providers[common.ProviderAWS]
	if !ok {
		return fmt.Errorf("AWS provider not initialized for project credentials")
	}
	credentials, err := requireCapability[CredentialsProvider](provider, "project credentials")
	if err != nil {
		return err
	}

	// ---- Docker Hub credentials ----
	if dockerHubCredentialsDeployNeeded(o.Project) {
		o.renderer.OnDockerHubCredentialsDeployStart()
		arn, err := credentials.EnsureDockerHubSecret(ctx)
		if err != nil {
			return fmt.Errorf("failed to ensure Docker Hub credentials secret: %w", err)
		}
		if arn != "" {
			now := time.Now().UTC()
			o.updateObservedAWS(func(aws *state.ProviderAWS) {
				meta := state.RefreshComponentMeta(aws.Secrets.DockerHub.Meta, now)
				aws.Secrets.DockerHub = state.DockerHubSecret{CredentialsSecretARN: arn, Meta: meta}
			})
			if err := credentials.EnsureRuntimePullThroughCacheRule(ctx, arn, true); err != nil {
				return o.checkpointFailure(
					fmt.Errorf("failed to reconcile ECR runtime cache: %w", err),
					"failed to persist Docker Hub credentials for retry",
				)
			}
			o.Project.Credentials.DockerHub.OnDeploy = ""
			if o.workspace != nil {
				o.workspace.desired.Credentials.DockerHub.OnDeploy = ""
			}
		}
		o.renderer.OnDockerHubCredentialsDeployComplete()
	} else if dockerHubCredentialsDeletePending(o.Project) {
		o.renderer.OnDockerHubCredentialsDeleteStart()
		if err := credentials.DeleteDockerHubSecret(ctx); err != nil {
			return fmt.Errorf("failed to delete Docker Hub credentials secret: %w", err)
		}
		o.updateObservedAWS(func(aws *state.ProviderAWS) { aws.Secrets.DockerHub = state.DockerHubSecret{} })
		o.clearDockerHubCredentialsFromPlan()
		o.renderer.OnDockerHubCredentialsDeleteComplete()
	}

	// ---- Hugging Face credentials ----
	if huggingFaceCredentialsDeployNeeded(o.Project) {
		o.renderer.OnHuggingFaceCredentialsDeployStart()
		arn, err := credentials.EnsureHuggingFaceSecret(ctx)
		if err != nil {
			return fmt.Errorf("failed to ensure Hugging Face credentials secret: %w", err)
		}
		if arn != "" {
			now := time.Now().UTC()
			o.updateObservedAWS(func(aws *state.ProviderAWS) {
				meta := state.RefreshComponentMeta(aws.Secrets.HuggingFace.Meta, now)
				aws.Secrets.HuggingFace = state.HuggingFaceSecret{CredentialsSecretARN: arn, Meta: meta}
			})
			o.Project.Credentials.HuggingFace.OnDeploy = ""
			if o.workspace != nil {
				o.workspace.desired.Credentials.HuggingFace.OnDeploy = ""
			}
		}
		o.renderer.OnHuggingFaceCredentialsDeployComplete()
	} else if huggingFaceCredentialsDeletePending(o.Project) {
		o.renderer.OnHuggingFaceCredentialsDeleteStart()
		if err := credentials.DeleteHuggingFaceSecret(ctx); err != nil {
			return fmt.Errorf("failed to delete Hugging Face credentials secret: %w", err)
		}
		o.updateObservedAWS(func(aws *state.ProviderAWS) { aws.Secrets.HuggingFace = state.HuggingFaceSecret{} })
		o.clearHuggingFaceCredentialsFromPlan()
		o.renderer.OnHuggingFaceCredentialsDeleteComplete()
	}

	return nil
}

func dockerHubCredentialsDeployNeeded(p *types.Project) bool {
	if p == nil || !p.Credentials.DockerHub.Configured() {
		return false
	}
	switch p.Credentials.DockerHub.OnDeploy {
	case common.ActionCreate, common.ActionUpdate:
		return true
	default:
		return false
	}
}

func dockerHubCredentialsActive(p *types.Project) bool {
	if p == nil || !p.Credentials.DockerHub.Configured() {
		return false
	}
	return p.Credentials.DockerHub.OnDeploy != common.ActionDelete
}

func dockerHubCredentialsDeletePending(p *types.Project) bool {
	if p == nil || !p.Credentials.DockerHub.Configured() {
		return false
	}
	return p.Credentials.DockerHub.OnDeploy == common.ActionDelete
}

func huggingFaceCredentialsDeployNeeded(p *types.Project) bool {
	if p == nil || !p.Credentials.HuggingFace.Configured() {
		return false
	}
	switch p.Credentials.HuggingFace.OnDeploy {
	case common.ActionCreate, common.ActionUpdate:
		return true
	default:
		return false
	}
}

func huggingFaceCredentialsActive(p *types.Project) bool {
	if p == nil || !p.Credentials.HuggingFace.Configured() {
		return false
	}
	return p.Credentials.HuggingFace.OnDeploy != common.ActionDelete
}

func huggingFaceCredentialsDeletePending(p *types.Project) bool {
	if p == nil || !p.Credentials.HuggingFace.Configured() {
		return false
	}
	return p.Credentials.HuggingFace.OnDeploy == common.ActionDelete
}

func (o *Orchestrator) clearDockerHubCredentialsFromPlan() {
	if o.Project == nil {
		return
	}
	o.Project.Credentials.DockerHub = plan.EmptyDockerHubCredentials()
	if o.workspace != nil {
		o.workspace.desired.Credentials.DockerHub = plan.EmptyDockerHubCredentials()
	}
}

func (o *Orchestrator) clearHuggingFaceCredentialsFromPlan() {
	if o.Project == nil {
		return
	}
	o.Project.Credentials.HuggingFace = plan.EmptyHuggingFaceCredentials()
	if o.workspace != nil {
		o.workspace.desired.Credentials.HuggingFace = plan.EmptyHuggingFaceCredentials()
	}
}

// deployNetworkFoundation creates VPC, subnets, and public routing (worker-ready).
func (o *Orchestrator) deployNetworkFoundation(ctx context.Context) error {
	network := o.Project.Network
	if network == nil {
		return nil
	}
	if network.Plan.Foundation.OnDeploy == common.ActionDelete {
		if err := o.drainStagingWorkersForNetworkDelete(ctx); err != nil {
			return err
		}
		if err := o.saveProjects(); err != nil {
			return fmt.Errorf("failed to persist staging worker drain state: %w", err)
		}
		return o.deployNetworkDelete(ctx, network)
	}
	if o.ExecutionPlan != nil && !o.ExecutionPlan.HasNetworkFoundationWork() {
		return nil
	}

	// The merged view can lag a journal or readiness update. Start from the
	// observed state before materializing skeleton nodes so stale view data
	// cannot overwrite deployed resource handles.
	network.State = repository.RuntimeNetworkState(o.StateProject.Network)
	types.MaterializeFoundationSkeleton(network)
	o.StateProject.Network = cloneInputNetwork(repository.ObservedNetworkState(networkProviderSnapshot(*network).State))

	provider, ok := o.Providers[common.ProviderAWS]
	if !ok {
		return fmt.Errorf("AWS provider not initialized for network deployment")
	}
	networkProvider, err := requireCapability[NetworkProvider](provider, "network deployment")
	if err != nil {
		return err
	}

	foundationAction := network.Plan.Foundation.OnDeploy
	if !common.HasOnDeploy(foundationAction) {
		foundationAction = common.ActionCreate
	}
	o.renderer.OnDeployStart(foundationAction)
	o.markNetworkJournalRunning(network, state.OperationCreate, types.StepAWSDeployStart)
	if persistErr := o.persistStateOnFailure(); persistErr != nil {
		return fmt.Errorf("failed to initialize deploy journal for network: %w", persistErr)
	}

	network.State = repository.RuntimeNetworkState(o.StateProject.Network)

	deployer := networkProvider.NetworkDeployer(networkProviderSnapshot(*network))
	if deployer == nil {
		return fmt.Errorf("provider returned no network deployer")
	}
	o.attachNetworkStepObserver(ctx, deployer, state.OperationCreate)

	deployment, err := deployer.DeployFoundation(ctx)
	if err != nil {
		o.updateNetworkStateAfterDeployFailure(network, err, networkDeploymentSnapshot(deployer))
		return o.checkpointFailure(fmt.Errorf("failed to deploy network foundation: %w", err), "failed to persist network foundation failure")
	}

	o.updateNetworkStateAfterFoundationDeploy(network, deployment)
	o.renderer.OnNetworkFoundationComplete(foundationAction)
	return nil
}

// deployNetworkEdge creates security groups, ALB, target group, and listener.
func (o *Orchestrator) deployNetworkEdge(ctx context.Context) error {
	network := o.Project.Network
	if network == nil {
		return nil
	}
	if network.Plan.Foundation.OnDeploy == common.ActionDelete {
		return nil
	}
	if !network.EdgeDeployNeeded() {
		return nil
	}

	network.State = repository.RuntimeNetworkState(o.StateProject.Network)

	provider, ok := o.Providers[common.ProviderAWS]
	if !ok {
		return fmt.Errorf("AWS provider not initialized for network deployment")
	}
	networkProvider, err := requireCapability[NetworkProvider](provider, "network deployment")
	if err != nil {
		return err
	}

	edgeAction := network.Plan.Edge.OnDeploy
	if !common.HasOnDeploy(edgeAction) {
		edgeAction = common.ActionCreate
	}
	o.renderer.OnNetworkEdgeStart(edgeAction)
	deployer := networkProvider.NetworkDeployer(networkProviderSnapshot(*network))
	if deployer == nil {
		return fmt.Errorf("provider returned no network deployer")
	}
	o.attachNetworkStepObserver(ctx, deployer, state.OperationCreate)

	existing := o.networkDeploymentFromState(network)
	deployment, err := deployer.DeployEdge(ctx, existing)
	if err != nil {
		o.updateNetworkStateAfterDeployFailure(network, err, networkDeploymentSnapshot(deployer))
		return o.checkpointFailure(fmt.Errorf("failed to deploy network edge: %w", err), "failed to persist network edge failure")
	}

	o.updateNetworkStateAfterDeploy(network, deployment)
	o.renderer.OnDeploySuccess(edgeAction)
	return nil
}

// deleteNetworkEdge removes ALB and other edge resources when edge delete is requested.
func (o *Orchestrator) deleteNetworkEdge(ctx context.Context) error {
	network := o.Project.Network
	if network == nil {
		return nil
	}
	if network.Plan.Foundation.OnDeploy == common.ActionDelete {
		return nil
	}
	if !network.EdgeDeleteNeeded() {
		return nil
	}

	network.State = repository.RuntimeNetworkState(o.StateProject.Network)

	provider, ok := o.Providers[common.ProviderAWS]
	if !ok {
		return fmt.Errorf("AWS provider not initialized for network deployment")
	}
	networkProvider, err := requireCapability[NetworkProvider](provider, "network deployment")
	if err != nil {
		return err
	}

	o.renderer.OnNetworkEdgeDeleteStart("network")
	o.beginNetworkEdgeDeleteJournal(network)
	deployer := networkProvider.NetworkDeployer(networkProviderSnapshot(*network))
	if deployer == nil {
		return fmt.Errorf("provider returned no network deployer")
	}
	o.attachNetworkStepObserver(ctx, deployer, state.OperationDelete)

	deletionState := o.networkDeploymentFromState(network)
	if err := deployer.DeleteEdge(ctx, deletionState); err != nil {
		o.updateNetworkStateAfterEdgeDeleteFailure(network, err)
		return o.checkpointFailure(fmt.Errorf("failed to delete network edge: %w", err), "failed to persist network edge deletion failure")
	}

	o.updateNetworkStateAfterEdgeDelete(network)
	o.renderer.OnNetworkEdgeDeleteComplete()
	return nil
}

func (o *Orchestrator) attachNetworkStepObserver(ctx context.Context, deployer NetworkDeployer, operation state.Operation) {
	if observable, ok := deployer.(StepObservableNetworkDeployer); ok {
		observable.SetDeployStepObserver(func(stepCtx context.Context, event deployment.StepEvent) error {
			if stepCtx == nil {
				stepCtx = ctx
			}
			o.renderer.OnStepEvent(event)
			if err := o.updateNetworkJournalFromStepEvent("", operation, event); err != nil {
				return err
			}
			return o.persistStateOnFailure()
		})
	}
}

func (o *Orchestrator) deployNetworkDelete(ctx context.Context, network *types.Network) error {
	provider, ok := o.Providers[common.ProviderAWS]
	if !ok {
		return fmt.Errorf("AWS provider not initialized for network deployment")
	}
	networkProvider, err := requireCapability[NetworkProvider](provider, "network deployment")
	if err != nil {
		return err
	}

	o.renderer.OnDeleteStart("network")
	o.markNetworkJournalRunning(network, state.OperationDelete, types.StepAWSDeleteStart)

	network.State = repository.RuntimeNetworkState(o.StateProject.Network)

	deployer := networkProvider.NetworkDeployer(networkProviderSnapshot(*network))
	if deployer == nil {
		return fmt.Errorf("provider returned no network deployer")
	}
	if observable, ok := deployer.(StepObservableNetworkDeployer); ok {
		observable.SetDeployStepObserver(func(stepCtx context.Context, event deployment.StepEvent) error {
			if stepCtx == nil {
				stepCtx = ctx
			}
			o.renderer.OnStepEvent(event)
			if err := o.updateNetworkJournalFromStepEvent("", state.OperationDelete, event); err != nil {
				return err
			}
			return o.persistStateOnFailure()
		})
	}
	deletionState := o.networkDeploymentFromState(network)
	if err := deployer.Delete(ctx, deletionState); err != nil {
		o.updateNetworkStateAfterDeleteFailure(network, err, networkDeploymentSnapshot(deployer))
		return o.checkpointFailure(fmt.Errorf("failed to delete network: %w", err), "failed to persist network deletion failure")
	}

	o.updateNetworkStateAfterDeleteSuccess()
	o.updatePlanAfterNetworkDeleteSuccess()
	o.renderer.OnDeleteSuccess("network")
	return nil
}

// deployServices deploys all service components.
func (o *Orchestrator) deployServices(ctx context.Context) error {
	o.refreshAssetViews()

	if o.Project.Network != nil && o.Project.Network.Plan.EdgeDesired() {
		needsServiceDeploy := false
		for i := range o.Project.Services {
			service := o.Project.Services[i]
			if service.OnDeploy == common.ActionDelete || service.OnDeploy == common.ActionNoop {
				continue
			}
			if o.serviceNeedsDeploy(service) {
				needsServiceDeploy = true
				break
			}
		}
		if needsServiceDeploy {
			if !types.NetworkEdgeComplete(o.observedRuntimeNetwork()) {
				return fmt.Errorf("network edge is not ready; wait for edge deploy to complete or fix network journal errors")
			}
		}
	}

	if o.Project.Network != nil && !o.Project.Network.Plan.EdgeDesired() {
		for i := range o.Project.Services {
			service := o.Project.Services[i]
			if service.OnDeploy == common.ActionDelete || service.OnDeploy == common.ActionNoop {
				continue
			}
			if o.serviceNeedsDeploy(service) && o.serviceDeployNeedsNetworkEdge(service) {
				return fmt.Errorf("network edge is not configured: run `lvx network edge add` before deploying services")
			}
		}
	}

	if err := o.runServiceDeletePhase(ctx); err != nil {
		return err
	}
	if o.DeployWatchDetached() {
		return nil
	}

	if err := o.provisionServices(ctx); err != nil {
		return err
	}

	if err := o.wireEndpointRoutingBeforeServiceBootstrap(ctx); err != nil {
		return err
	}

	return o.runServiceBootstrapPhase(ctx)
}

// finishAfterWatchDetach ends the deploy footer and tells the caller to stop
// before later phases consume resources that are still in flight. The operator
// explicitly resumes those phases with a subsequent `lvx deploy` invocation.
func (o *Orchestrator) finishAfterWatchDetach() bool {
	if !o.DeployWatchDetached() {
		return false
	}
	o.renderer.Footer(true)
	return true
}

func (o *Orchestrator) serviceNeedsDeploy(service types.Service) bool {
	if service.OnDeploy == common.ActionNoop || service.OnDeploy == common.ActionDelete {
		return false
	}
	if service.OnDeploy == common.ActionUpdate {
		return true
	}
	if service.State.Status == "" {
		return service.OnDeploy == common.ActionCreate
	}
	return service.State.Status != state.ServiceStatusActive
}

func (o *Orchestrator) serviceDeployNeedsNetworkEdge(service types.Service) bool {
	return servicescaling.DeployNeedsNetworkEdge(
		service.OnDeploy,
		service.State.Status,
		service.State.ReconciledScaling,
		service.Plan.Scaling,
	)
}

func endpointNeedsDeploy(endpoint types.Endpoint) bool {
	if endpoint.OnDeploy == common.ActionNoop || endpoint.OnDeploy == common.ActionDelete {
		return false
	}
	if endpoint.OnDeploy == common.ActionUpdate {
		return true
	}
	if endpoint.State.Status == "" {
		return endpoint.OnDeploy == common.ActionCreate
	}
	if endpoint.State.Status == state.EndpointStatusActive && endpointMissingPersistedURL(endpoint) {
		return true
	}
	return endpoint.State.Status != state.EndpointStatusActive
}

func endpointMissingPersistedURL(endpoint types.Endpoint) bool {
	if endpoint.State.AWS == nil {
		return true
	}
	return strings.TrimSpace(endpoint.State.AWS.URL) == ""
}

func endpointNeedsDelete(endpoint types.Endpoint) bool {
	return endpoint.OnDeploy == common.ActionDelete
}

func (o *Orchestrator) hasEndpointsNeedingDeploy() bool {
	if o == nil || o.Project == nil {
		return false
	}
	for _, endpoint := range o.Project.Endpoints {
		if endpointNeedsDeploy(endpoint) {
			return true
		}
		if o.endpointNeedsRoutingInfraDeploy(endpoint) {
			return true
		}
	}
	return false
}

func (o *Orchestrator) hasEndpointsNeedingDelete() bool {
	if o == nil || o.Project == nil {
		return false
	}
	for _, endpoint := range o.Project.Endpoints {
		if endpointNeedsDelete(endpoint) {
			return true
		}
	}
	if o.ExecutionPlan != nil && len(o.ExecutionPlan.Diff.Endpoints.ToDestroy) > 0 {
		return true
	}
	return false
}

// deployStagingWorkers enqueues staging tasks and launches ephemeral EC2 workers.
func (o *Orchestrator) deployStagingWorkers(ctx context.Context) error {
	if o.shouldSkipModelStagingWorkerPhase() {
		return nil
	}
	if err := o.absentFoundationWorkerError("staging models"); err != nil {
		return err
	}
	if !o.stagingRequiresNetworkFoundation() {
		return nil
	}
	provider, bucket, _, ok := o.stagingProviderContext()
	if !ok {
		return nil
	}

	models := collectStagingModels(
		o.Project.Assets.Models,
		o.StateProject.Models,
		o.Project.Assets.Images,
		o.Project.Assets.StateImages,
	)
	if len(models) == 0 {
		return nil
	}

	staging, capErr := requireCapability[ModelStagingProvider](provider, "model staging")
	if capErr != nil {
		return capErr
	}

	if err := o.ensureFoundationPublicRoutingForStaging(ctx); err != nil {
		return err
	}

	o.seedStateModels(models)

	stagingSubnetID, err := o.stagingSubnetID()
	if err != nil {
		return err
	}

	launchOpts := DefaultStagingQueueOptions()
	if !o.modelStagingWorkerLaunchEnabled() {
		launchOpts.LaunchWorker = false
	} else if o.renderer != nil {
		launchOpts.WorkerLaunch = o.renderer.ModelStagingWorkerLaunchHooks()
	}

	q, infra, err := staging.EnsureModelStagingQueue(ctx, bucket, stagingSubnetID, models, o.StateProject.Models, o.existingModelWorkerInfra(), launchOpts)
	if err != nil {
		return fmt.Errorf("failed to ensure model staging queue: %w", err)
	}
	if q != nil {
		o.storeModelStagingQueue(q)
	}
	if infra != nil {
		o.storeModelWorkerInfra(infra)
	}

	return nil
}

// deployModelStaging watches the model staging queue until tasks reach a terminal state.
func (o *Orchestrator) deployModelStaging(ctx context.Context) error {
	if err := o.absentFoundationWorkerError("staging models"); err != nil {
		return err
	}
	if !o.stagingRequiresNetworkFoundation() {
		return nil
	}
	provider, bucket, _, ok := o.stagingProviderContext()
	if !ok {
		return nil
	}

	models := collectModelsForStagingWatch(o)
	if len(models) == 0 {
		return nil
	}

	staging, capErr := requireCapability[ModelStagingProvider](provider, "model staging")
	if capErr != nil {
		return capErr
	}

	stagingSubnetID, err := o.stagingSubnetID()
	if err != nil {
		return err
	}

	pollOpts := &StagingQueueOptions{LaunchWorker: false}
	modelQueue, _, err := staging.EnsureModelStagingQueue(ctx, bucket, stagingSubnetID, models, o.StateProject.Models, o.existingModelWorkerInfra(), pollOpts)
	if err != nil {
		return fmt.Errorf("failed to read model staging queue: %w", err)
	}
	if modelQueue == nil {
		return nil
	}
	o.storeModelStagingQueue(modelQueue)

	failed, err := o.watchModelStagingQueue(ctx, staging, bucket, stagingSubnetID, models, modelQueue)
	if err != nil {
		return err
	}

	if err := o.reconcileStaging(o.deployCtx(ctx)); err != nil {
		return fmt.Errorf("failed to reconcile model staging state: %w", err)
	}
	if err := o.persistModelStagingWatchFailure(failed); err != nil {
		return err
	}
	return nil
}

// deployImageBuildWorkers writes per-image build tasks and launches ephemeral EC2 workers.
func (o *Orchestrator) deployImageBuildWorkers(ctx context.Context) error {
	if o.shouldSkipImageBuildWorkerPhase() {
		return nil
	}
	if err := o.absentFoundationWorkerError("building images"); err != nil {
		return err
	}
	if !o.stagingRequiresNetworkFoundation() {
		return nil
	}
	provider, bucket, dockerHubSecret, ok := o.stagingProviderContext()
	if !ok {
		return nil
	}

	images := collectImagesForBuildWatch(o)
	if len(images) == 0 {
		return nil
	}

	builds, capErr := requireCapability[ImageBuildProvider](provider, "image builds")
	if capErr != nil {
		return capErr
	}

	o.seedStateImages(images)
	o.seedStateModelsForImageBuild(images)

	stagingSubnetID, err := o.stagingSubnetID()
	if err != nil {
		return err
	}

	launchOpts := DefaultImageBuildOptions()
	if o.ResumeMode && !o.imageBuildWorkerLaunchEnabled() {
		launchOpts.LaunchWorkers = false
	}
	launchOpts.LvxAuthUpload = &LvxAuthUploadHooks{
		OnArchUploadStart:    o.renderer.OnLvxAuthArchUploadStart,
		OnArchUploadComplete: o.renderer.OnLvxAuthArchUploadComplete,
	}
	updatedImages, infra, err := builds.EnsureImageBuilds(
		ctx, bucket, stagingSubnetID, dockerHubSecret, images, o.StateProject.Images, o.StateProject.Models,
		o.existingImageBuildWorkerInfra(), launchOpts,
	)
	if updatedImages != nil {
		o.StateProject.Images = updatedImages
	}
	if infra != nil {
		o.storeImageBuildWorkerInfra(infra)
	}
	if err != nil {
		if persistErr := o.persistStateOnFailure(); persistErr != nil {
			return fmt.Errorf("failed to ensure image builds: %w (also failed to persist state: %v)", err, persistErr)
		}
		return fmt.Errorf("failed to ensure image builds: %w", err)
	}
	return nil
}

// deployImageBuildWatch watches in-flight image builds until terminal or the
// user detaches. The result preserves that outcome independently of errors so
// the deploy caller can make an explicit persistence and exit-status decision.
func (o *Orchestrator) deployImageBuildWatch(ctx context.Context) (imageBuildWatchResult, error) {
	if err := o.absentFoundationWorkerError("building images"); err != nil {
		return imageBuildWatchResult{Outcome: imageBuildWatchInterrupted}, err
	}
	if !o.stagingRequiresNetworkFoundation() {
		return imageBuildWatchResult{Outcome: imageBuildWatchNoop}, nil
	}
	provider, bucket, dockerHubSecret, ok := o.stagingProviderContext()
	if !ok {
		return imageBuildWatchResult{Outcome: imageBuildWatchNoop}, nil
	}

	images := collectImagesForBuildWatch(o)
	if len(images) == 0 {
		result := imageBuildWatchResult{Outcome: imageBuildWatchNoop}
		if o.ExecutionPlan != nil && o.ExecutionPlan.Diff != nil {
			built := o.ExecutionPlan.Diff.Images.ToBuild
			o.renderer.OnImageBuildsAlreadyComplete(o.StateProject.Images, built, assetNamesFromImages(built))
			if observed, terminal := imageBuildWatchTerminalResult(o.StateProject.Images, built); terminal {
				result = observed
				if result.hasFailures() {
					o.renderer.OnImageBuildPartialFailure(o.StateProject.Images, built, assetNamesFromImages(built))
				}
			}
		}
		return result, nil
	}

	builds, capErr := requireCapability[ImageBuildProvider](provider, "image builds")
	if capErr != nil {
		return imageBuildWatchResult{Outcome: imageBuildWatchInterrupted}, capErr
	}

	stagingSubnetID, err := o.stagingSubnetID()
	if err != nil {
		return imageBuildWatchResult{Outcome: imageBuildWatchInterrupted}, err
	}

	pollOpts := &ImageBuildOptions{LaunchWorkers: false}
	updatedImages, _, err := builds.EnsureImageBuilds(
		ctx, bucket, stagingSubnetID, dockerHubSecret, images, o.StateProject.Images, o.StateProject.Models,
		o.existingImageBuildWorkerInfra(), pollOpts,
	)
	if err != nil {
		return imageBuildWatchNonterminalResult(o.StateProject.Images, images, imageBuildWatchInterrupted),
			fmt.Errorf("failed to poll image builds: %w", err)
	}
	if updatedImages != nil {
		o.StateProject.Images = updatedImages
	}

	result, err := o.watchImageBuilds(ctx, builds, bucket, stagingSubnetID, dockerHubSecret, images)
	if err != nil {
		return result, err
	}

	if err := o.reconcileStaging(o.deployCtx(ctx)); err != nil {
		return result, fmt.Errorf("failed to reconcile image build state: %w", err)
	}
	return result, nil
}

func (o *Orchestrator) stagingProviderContext() (CloudProvider, string, string, bool) {
	provider := o.Providers[common.ProviderAWS]
	if o.StateProject.Provider.AWS == nil ||
		o.StateProject.Provider.AWS.Storage.BucketName == "" {
		return nil, "", "", false
	}
	bucket := o.StateProject.Provider.AWS.Storage.BucketName
	dockerHubSecret := o.StateProject.Provider.AWS.Secrets.DockerHub.CredentialsSecretARN
	return provider, bucket, dockerHubSecret, true
}

func (o *Orchestrator) stagingSubnetID() (string, error) {
	o.refreshNetworkView()
	network := o.observedRuntimeNetwork()
	if network == nil {
		network = o.Project.Network
	}
	return StagingSubnetFromNetwork(network)
}

// refreshNetworkView copies network state from the state file
// view into the merged runtime project. Foundation/edge deploy updates StateProject
// first; staging worker subnet failover reads p.project.Network and must see the same
// subnets and public_routing readiness.
func (o *Orchestrator) refreshNetworkView() {
	if o == nil || o.Project == nil || o.Project.Network == nil {
		return
	}
	if o.StateProject == nil {
		return
	}
	snapshot := types.Network{State: repository.RuntimeNetworkState(o.StateProject.Network)}
	o.Project.Network.State = networkProviderSnapshot(snapshot).State
}

func (o *Orchestrator) ensureFoundationPublicRoutingForStaging(ctx context.Context) error {
	if !o.stagingRequiresNetworkFoundation() {
		return nil
	}
	network := o.Project.Network
	if network == nil {
		return fmt.Errorf("network foundation must complete before staging workers can launch")
	}
	provider, ok := o.Providers[common.ProviderAWS]
	if !ok {
		return fmt.Errorf("AWS provider not initialized for network deployment")
	}
	networkProvider, err := requireCapability[NetworkProvider](provider, "network deployment")
	if err != nil {
		return err
	}

	network.State = repository.RuntimeNetworkState(o.StateProject.Network)
	deployer := networkProvider.NetworkDeployer(networkProviderSnapshot(*network))
	if deployer == nil {
		return fmt.Errorf("provider returned no network deployer")
	}
	repairNeeded, err := deployer.FoundationRepairNeeded(ctx)
	if err != nil {
		return fmt.Errorf("failed to verify network foundation for staging: %w", err)
	}
	if repairNeeded {
		return fmt.Errorf("network foundation public routing is not ready in AWS; run `lvx deploy` to repair foundation before launching staging workers")
	}
	return nil
}

// watchModelStagingQueue appends model-staging log lines until tasks finish or the user detaches (Enter / Ctrl+C).
func (o *Orchestrator) watchModelStagingQueue(
	ctx context.Context,
	provider ModelStagingProvider,
	bucket, stagingSubnetID string,
	models []plan.Model,
	modelQueue *common.StagingQueue,
) (int, error) {
	modelNames := make(map[string]string, len(models))
	for _, m := range models {
		modelNames[m.ID] = m.Name
	}

	pollOpts := &StagingQueueOptions{LaunchWorker: false}

	term, failed := queueTerminal(modelQueue)
	if term {
		if failed {
			o.renderer.OnStagingPartialFailure(modelQueue, modelNames)
		} else {
			o.renderer.OnStagingComplete()
		}
		return countFailedStagingTasks(modelQueue), nil
	}

	enterCh := o.stagingEnterChannel()
	ticker := time.NewTicker(defaults.EC2TempWorkerActivePollInterval)
	defer ticker.Stop()

	o.renderer.StartModelStagingWatch()
	o.renderer.UpdateModelStagingWatch(modelQueue, modelNames)

	for {
		select {
		case <-ctx.Done():
			if userCanceledDeployContext(ctx) {
				o.renderer.EndStagingWatchAfterUserDetach()
				o.noteWatchUserDetach(ctx)
				return 0, nil
			}
			o.renderer.EndStagingWatch()
			return 0, ctx.Err()

		case <-enterCh:
			o.renderer.EndStagingWatchAfterUserDetach()
			o.noteWatchUserDetach(ctx)
			return 0, nil

		case <-ticker.C:
			if mq, _, err := provider.EnsureModelStagingQueue(ctx, bucket, stagingSubnetID, models, o.StateProject.Models, o.existingModelWorkerInfra(), pollOpts); err == nil && mq != nil {
				modelQueue = mq
				o.storeModelStagingQueue(mq)
			}

			term, failed = queueTerminal(modelQueue)
			o.renderer.UpdateModelStagingWatch(modelQueue, modelNames)

			if term {
				if failed {
					o.renderer.EndStagingWatchFailed()
					o.renderer.OnStagingPartialFailure(modelQueue, modelNames)
				} else {
					o.renderer.EndStagingWatch()
					o.renderer.OnStagingComplete()
				}
				return countFailedStagingTasks(modelQueue), nil
			}
		}
	}
}

// watchImageBuilds appends image-build log lines until builds finish or the user detaches (Enter / Ctrl+C).
func (o *Orchestrator) watchImageBuilds(
	ctx context.Context,
	provider ImageBuildProvider,
	bucket, stagingSubnetID, dockerHubSecret string,
	images []plan.Image,
) (imageBuildWatchResult, error) {
	// Completed images can disappear from the pending list between launch and
	// watch. Keep confirmed ready operations in the result scope, without polling
	// them, so a resumed mixed outcome remains partial rather than all-failed.
	displayImages := images
	resultImages := images
	if o.ExecutionPlan != nil && o.ExecutionPlan.Diff != nil {
		resultImages = append([]plan.Image(nil), images...)
		if o.renderer.Verbose() {
			displayImages = append([]plan.Image(nil), images...)
		}
		seen := make(map[string]bool, len(images))
		for _, img := range images {
			seen[img.ID] = true
		}
		stateByID := deployment.IndexStateImages(o.StateProject.Images)
		for _, img := range o.ExecutionPlan.Diff.Images.ToBuild {
			if !seen[img.ID] && stateByID[img.ID].Status == state.ImageStatusReady {
				resultImages = append(resultImages, img)
				if o.renderer.Verbose() {
					displayImages = append(displayImages, img)
				}
				seen[img.ID] = true
			}
		}
	}
	imageNames := assetNamesFromImages(displayImages)

	pollOpts := &ImageBuildOptions{LaunchWorkers: false}

	result, term := imageBuildWatchTerminalResult(o.StateProject.Images, resultImages)
	if term {
		o.renderer.OnImageBuildsAlreadyComplete(o.StateProject.Images, displayImages, imageNames)
		if result.hasFailures() {
			o.renderer.OnImageBuildPartialFailure(o.StateProject.Images, resultImages, imageNames)
		} else {
			o.renderer.OnStagingComplete()
		}
		return result, nil
	}

	enterCh := o.stagingEnterChannel()
	pollInterval := defaults.EC2TempWorkerActivePollInterval / 2
	if pollInterval < 3*time.Second {
		pollInterval = 3 * time.Second
	}
	ticker := time.NewTicker(pollInterval)
	defer ticker.Stop()

	reconnect := o.ResumeMode || o.renderer.ImageBuildWatchIsReconnect(o.StateProject.Images, images)
	if !reconnect {
		for _, img := range images {
			if msg, ok := instance.ImageSoftSizingMessage(img); ok {
				o.renderer.OnImageInstanceSizingHint(msg)
			}
		}
	}
	o.renderer.StartImageBuildWatch(reconnect)
	o.renderer.UpdateImageBuildWatch(o.StateProject.Images, displayImages, imageNames)

	for {
		select {
		case <-ctx.Done():
			if userCanceledDeployContext(ctx) {
				o.renderer.EndStagingWatchAfterUserDetach()
				o.noteWatchUserDetach(ctx)
				return imageBuildWatchNonterminalResult(o.StateProject.Images, resultImages, imageBuildWatchDetached), nil
			}
			o.renderer.EndImageBuildWatchFailed()
			return imageBuildWatchNonterminalResult(o.StateProject.Images, resultImages, imageBuildWatchInterrupted), ctx.Err()

		case <-enterCh:
			o.renderer.EndStagingWatchAfterUserDetach()
			o.noteWatchUserDetach(ctx)
			return imageBuildWatchNonterminalResult(o.StateProject.Images, resultImages, imageBuildWatchDetached), nil

		case <-ticker.C:
			if updated, _, err := provider.EnsureImageBuilds(
				ctx, bucket, stagingSubnetID, dockerHubSecret, images, o.StateProject.Images, o.StateProject.Models,
				o.existingImageBuildWorkerInfra(), pollOpts,
			); err == nil && updated != nil {
				o.StateProject.Images = updated
			}

			result, term = imageBuildWatchTerminalResult(o.StateProject.Images, resultImages)
			o.renderer.UpdateImageBuildWatch(o.StateProject.Images, displayImages, imageNames)

			if term {
				if result.hasFailures() {
					o.renderer.EndImageBuildWatchFailed()
					o.renderer.OnImageBuildPartialFailure(o.StateProject.Images, resultImages, imageNames)
				} else {
					o.renderer.EndStagingWatch()
					o.renderer.OnStagingComplete()
				}
				return result, nil
			}
		}
	}
}

func (o *Orchestrator) stagingEnterChannel() chan struct{} {
	enterCh := make(chan struct{}, 1)
	if StdinIsTerminal() {
		go func() {
			bufio.NewReader(os.Stdin).ReadString('\n') //nolint:errcheck
			select {
			case enterCh <- struct{}{}:
			default:
			}
		}()
	}
	return enterCh
}

// queueTerminal reports whether every task in the queue has reached a terminal state
// (SUCCEEDED, FAILED, or CANCELLED).  It also reports whether any task failed.
// A nil queue is treated as fully terminal with no failures.
func queueTerminal(queue *common.StagingQueue) (allTerminal bool, anyFailed bool) {
	if queue == nil {
		return true, false
	}
	for _, t := range queue.Tasks {
		switch t.Status {
		case common.StagingTaskStatusSucceeded:
			// done OK - keep going
		case common.StagingTaskStatusFailed, common.StagingTaskStatusCancelled:
			anyFailed = true
		default:
			// QUEUED or RUNNING - still in progress
			return false, false
		}
	}
	return true, anyFailed
}

func countFailedStagingTasks(queue *common.StagingQueue) int {
	if queue == nil {
		return 0
	}
	failed := 0
	for _, task := range queue.Tasks {
		if task.Status == common.StagingTaskStatusFailed || task.Status == common.StagingTaskStatusCancelled {
			failed++
		}
	}
	return failed
}

// collectStagingModels returns models that require staging per on_deploy intent or retry state.
// Models covered by a pending integrated image build are excluded.
func collectStagingModels(
	models []plan.Model,
	stateModels []state.Model,
	images []plan.Image,
	stateImages []state.Image,
) []plan.Model {
	stateMap := make(map[string]state.Model, len(stateModels))
	for _, sm := range stateModels {
		stateMap[sm.ID] = sm
	}
	var result []plan.Model
	for _, m := range models {
		if m.OnDeploy == common.ActionDelete || m.Resolved == nil {
			continue
		}
		if readiness.ModelCoveredByImageBuild(m, images, stateModels, stateImages) {
			continue
		}
		sm, exists := stateMap[m.ID]
		if exists && sm.Status == state.ModelStatusReady {
			continue
		}
		if m.OnDeploy == common.ActionCreate || m.OnDeploy == common.ActionUpdate {
			result = append(result, m)
			continue
		}
		if exists && sm.Status != state.ModelStatusReady {
			result = append(result, m)
		}
	}
	return result
}

// collectImagesToBuild returns images that require building once model and runtime
// inputs are satisfied (including integrated HF acquisition during build).
func collectImagesToBuild(
	images []plan.Image,
	stateImages []state.Image,
	stateModels []state.Model,
) []plan.Image {
	stateMap := make(map[string]state.Image, len(stateImages))
	for _, si := range stateImages {
		stateMap[si.ID] = si
	}

	var result []plan.Image
	for _, img := range images {
		if img.OnDeploy == common.ActionDelete || img.Resolved == nil {
			continue
		}
		if !readiness.ImageBuildModelReady(img, stateModels) {
			continue
		}
		if !readiness.ImageBuildRuntimeReady(img) {
			continue
		}
		si, exists := stateMap[img.ID]
		if exists && si.Status == state.ImageStatusReady &&
			si.Build.Destination.Fingerprint == img.Resolved.Fingerprint &&
			si.Build.Destination.AMIID != "" {
			continue
		}
		if img.OnDeploy == common.ActionCreate || img.OnDeploy == common.ActionUpdate {
			result = append(result, img)
			continue
		}
		if !exists || si.Status != state.ImageStatusReady {
			result = append(result, img)
			continue
		}
		if si.Build.Destination.Fingerprint != img.Resolved.Fingerprint {
			result = append(result, img)
		}
	}
	return result
}

// storeModelStagingQueue saves a snapshot of the staging queue into project state.
func (o *Orchestrator) storeModelStagingQueue(queue *common.StagingQueue) {
	if o.StateProject.Provider.AWS == nil {
		return
	}
	if queue == nil {
		o.updateObservedAWS(func(aws *state.ProviderAWS) { aws.TempEC2Workers.SetModelStagingQueue(nil) })
		return
	}
	snapshot := deployment.CloneStagingQueue(*queue)
	o.updateObservedAWS(func(aws *state.ProviderAWS) { aws.TempEC2Workers.SetModelStagingQueue(&snapshot) })
}

// storeModelWorkerInfra persists the project-scoped IAM/SG resources for the model
// staging worker into project state so they can be reused on subsequent deploys.
func (o *Orchestrator) storeModelWorkerInfra(infra *state.WorkerInfra) {
	if o.StateProject.Provider.AWS == nil || infra == nil {
		return
	}
	o.updateObservedAWS(func(aws *state.ProviderAWS) { aws.ModelWorkerInfra = *infra })
}

// existingModelWorkerInfra returns any previously-recorded model worker infra from state.
func (o *Orchestrator) existingModelWorkerInfra() *state.WorkerInfra {
	if o.StateProject.Provider.AWS == nil {
		return nil
	}
	infra := o.StateProject.Provider.AWS.ModelWorkerInfra
	if !infra.Configured() {
		return nil
	}
	return &infra
}

// seedStateModels ensures o.StateProject.Models has a StateModel entry for every plan model that
// requires staging. Entries already present (by ID) are left untouched.
func (o *Orchestrator) seedStateModels(models []plan.Model) {
	for _, m := range models {
		if m.OnDeploy == common.ActionDelete || m.Resolved == nil {
			continue
		}
		found := false
		for _, sm := range o.StateProject.Models {
			if sm.ID == m.ID {
				found = true
				break
			}
		}
		if !found {
			sm, ok := planstate.StagingModel(m)
			if !ok {
				continue
			}
			o.StateProject.Models = append(o.StateProject.Models, sm)
		}
	}
}

// seedStateModelsForImageBuild ensures state model entries exist for models that will
// be acquired during integrated image build (HF download in the build worker).
func (o *Orchestrator) seedStateModelsForImageBuild(images []plan.Image) {
	planByID := make(map[string]plan.Model, len(o.Project.Assets.Models))
	for _, m := range o.Project.Assets.Models {
		planByID[m.ID] = m
	}

	var toSeed []plan.Model
	for _, img := range images {
		if img.ModelID == "" || img.Resolved == nil {
			continue
		}
		if img.Resolved.Model.Source.BuildContentKey() == "" {
			continue
		}
		alreadySeeded := false
		for _, sm := range o.StateProject.Models {
			if sm.ID == img.ModelID {
				alreadySeeded = true
				break
			}
		}
		if alreadySeeded {
			continue
		}
		if pm, ok := planByID[img.ModelID]; ok {
			toSeed = append(toSeed, pm)
		} else {
			toSeed = append(toSeed, plan.Model{
				Component: plan.Component{ID: img.ModelID, Name: img.ModelID},
				Resolved:  &plan.ModelResolution{Source: img.Resolved.Model.Source},
			})
		}
	}
	o.seedStateModels(toSeed)
}

// seedStateImages ensures o.StateProject.Images has an entry for every plan service
// image that requires building.
func (o *Orchestrator) seedStateImages(images []plan.Image) {
	for _, img := range images {
		if img.OnDeploy == common.ActionDelete || img.Resolved == nil {
			continue
		}
		found := false
		for _, si := range o.StateProject.Images {
			if si.ID == img.ID {
				found = true
				break
			}
		}
		if !found {
			si, ok := planstate.StagingImage(img)
			if !ok {
				continue
			}
			o.StateProject.Images = append(o.StateProject.Images, si)
		}
	}
}

// storeImageBuildWorkerInfra persists shared IAM/SG resources for build workers.
func (o *Orchestrator) storeImageBuildWorkerInfra(infra *state.WorkerInfra) {
	if o.StateProject.Provider.AWS == nil || infra == nil {
		return
	}
	o.updateObservedAWS(func(aws *state.ProviderAWS) { aws.ImageBuildWorkerInfra = *infra })
}

func (o *Orchestrator) existingImageBuildWorkerInfra() *state.WorkerInfra {
	if o.StateProject.Provider.AWS == nil {
		return nil
	}
	infra := o.StateProject.Provider.AWS.ImageBuildWorkerInfra
	if !infra.Configured() {
		return nil
	}
	return &infra
}

// reconcileStaging syncs S3 queue state, manifests, and ECR image availability back into
// the local state (stateModels / stateImages) before any new deploy work begins.
func (o *Orchestrator) reconcileStaging(ctx context.Context) error {
	provider, ok := o.Providers[common.ProviderAWS]
	if !ok {
		if o.StateProject.Provider.AWS == nil || o.StateProject.Provider.AWS.Storage.BucketName == "" {
			return nil
		}
		return fmt.Errorf("AWS provider not initialized for staging reconciliation")
	}
	capability, err := requireCapability[StagingReconciler](provider, "staging reconciliation")
	if err != nil {
		if o.StateProject.Provider.AWS == nil || o.StateProject.Provider.AWS.Storage.BucketName == "" {
			o.refreshAssetViews()
			return nil
		}
		return err
	}

	// Reconciliation receives the full project; isolate every component even
	// though providers normally update only workers and assets.
	sp := cloneObservedProject(*o.StateProject)
	if err := capability.ReconcileProjectStaging(ctx, &sp); err != nil {
		return err
	}

	o.setObservedProvider(sp.Provider)
	o.StateProject.Models = cloneObservedModels(sp.Models)
	o.StateProject.Images = cloneObservedImages(sp.Images)
	o.refreshAssetViews()
	return nil
}

// refreshAssetViews copies live staging state (models, images)
// into Project.Assets so service binding sees build results from the current run.
func (o *Orchestrator) refreshAssetViews() {
	if o == nil || o.Project == nil {
		return
	}
	o.Project.Assets.StateModels = cloneObservedModels(o.StateProject.Models)
	o.Project.Assets.StateImages = cloneObservedImages(o.StateProject.Images)
}

func (o *Orchestrator) networkFoundationDeletePending() bool {
	network := o.Project.Network
	return network != nil && network.Plan.Foundation.OnDeploy == common.ActionDelete
}

func (o *Orchestrator) projectDeletePending() bool {
	return o.Project != nil && o.Project.OnDeploy == common.ActionDelete
}

// stagingRequiresNetworkFoundation reports whether staging phases need a deployed
// network foundation (VPC + public routing). Staging is skipped when foundation
// delete is pending or foundation is not desired (e.g. after a successful delete).
func (o *Orchestrator) stagingRequiresNetworkFoundation() bool {
	if o.projectDeletePending() || o.networkFoundationDeletePending() {
		return false
	}
	network := o.Project.Network
	return network != nil && network.Plan.FoundationDesired()
}

// absentFoundationWorkerError fails a staging or image-build phase that would
// otherwise no-op. Teardown deploys still skip workers: the VPC is going away,
// and failing after that delete would leave a half-applied run.
func (o *Orchestrator) absentFoundationWorkerError(before string) error {
	if o.stagingRequiresNetworkFoundation() || o.workersSkippedForTeardown() {
		return nil
	}
	return fmt.Errorf("network foundation is not enabled: run `lvx network foundation add` before %s", before)
}

func (o *Orchestrator) workersSkippedForTeardown() bool {
	if o.projectDeletePending() || o.networkFoundationDeletePending() {
		return true
	}
	ep := o.ExecutionPlan
	if ep == nil || ep.Diff == nil {
		return false
	}
	return ep.HasNetworkDestroy() || ep.HasProjectDeletePending()
}

func (o *Orchestrator) drainStagingWorkersForNetworkDelete(ctx context.Context) error {
	provider, ok := o.Providers[common.ProviderAWS]
	if !ok {
		if o.StateProject.Provider.AWS == nil {
			return nil
		}
		return fmt.Errorf("AWS provider not initialized for staging worker drain")
	}

	capability, err := requireCapability[StagingDrainer](provider, "staging worker drain")
	if err != nil {
		return err
	}

	sp := cloneObservedProject(*o.StateProject)
	drainErr := capability.DrainStagingWorkers(ctx, &sp)
	o.setObservedProvider(sp.Provider)
	o.StateProject.Models = cloneObservedModels(sp.Models)
	o.StateProject.Images = cloneObservedImages(sp.Images)
	o.refreshAssetViews()
	if drainErr != nil {
		return o.checkpointFailure(fmt.Errorf("failed to stop staging workers before network delete: %w", drainErr), "failed to persist staging worker drain state")
	}
	return nil
}

// serviceAssetsReady returns (true, "") when the service's linked image is READY.
func (o *Orchestrator) serviceAssetsReady(service types.Service) (bool, string) {
	imageID := service.Plan.ImageID
	if imageID == "" {
		return false, fmt.Sprintf("Service %s has no image_id configured", service.DisplayName())
	}

	for _, si := range o.StateProject.Images {
		if si.ID != imageID {
			continue
		}
		switch si.Status {
		case state.ImageStatusReady:
			if planImg := assets.FindImageByID(o.Project.Assets.Images, imageID); planImg != nil &&
				planImg.Resolved != nil &&
				si.Build.Destination.Fingerprint != "" &&
				planImg.Resolved.Fingerprint != si.Build.Destination.Fingerprint {
				return false, fmt.Sprintf(
					"Service %s is waiting for image %s to be rebuildd (fingerprint mismatch).\n\nRun `lvx deploy` to rebuild the image.",
					service.DisplayName(), si.Name,
				)
			}
			return true, ""
		case state.ImageStatusBuilding:
			phase := si.Build.PhaseLabel()
			pct := si.Build.Progress.Percent
			return false, fmt.Sprintf(
				"Service %s is waiting for image build to complete.\n\nImage: %s\nStatus: BUILDING / %s / %d%%\n\nRun `lvx deploy` again to reconcile build progress.",
				service.DisplayName(), si.Name, phase, pct,
			)
		case state.ImageStatusStale:
			return false, fmt.Sprintf(
				"Service %s is waiting for image %s to be rebuildd (STALE).\n\nRun `lvx deploy` to rebuild the image.",
				service.DisplayName(), si.Name,
			)
		case state.ImageStatusError:
			detail := fmt.Sprintf(
				"Service %s cannot deploy because image %s is in ERROR state.",
				service.DisplayName(), si.Name,
			)
			detail += si.Build.ErrorDetailSuffix()
			if common.ImageBuildFailureHasDiagnostics(si.Build.Error) {
				detail += "\n\nRun `lvx staging -v` for captured diagnostics."
			} else {
				detail += "\n\nRun `lvx staging` for details."
			}
			return false, detail
		default:
			return false, fmt.Sprintf(
				"Service %s is waiting for image %s to reach READY.\n\nRun `lvx deploy` to build the image.",
				service.DisplayName(), si.Name,
			)
		}
	}

	return false, fmt.Sprintf(
		"Service %s references image %s which has not been built yet.\n\nRun `lvx deploy` to build the image.",
		service.DisplayName(), imageID,
	)
}

// checkQueueComplete inspects all tasks in the queue.
// It returns (true, "") when every task has SUCCEEDED,
// (false, taskID) when a FAILED or CANCELLED task is found,
// and (false, "") when work is still in progress.
func checkQueueComplete(queue *common.StagingQueue) (allDone bool, failedID string) {
	if queue == nil {
		return true, ""
	}
	for _, t := range queue.Tasks {
		switch t.Status {
		case common.StagingTaskStatusFailed, common.StagingTaskStatusCancelled:
			return false, t.ID
		case common.StagingTaskStatusSucceeded:
			// good
		default:
			// QUEUED or RUNNING - not done yet
			return false, ""
		}
	}
	return true, ""
}

func (o *Orchestrator) stateProjectForWrite() state.Project {
	sp := cloneObservedProject(*o.StateProject)
	now := time.Now().UTC()
	sp.Meta.UpdatedAt = &now
	sp.Meta.CLIVer = version.CurrentCLIVer
	return sp
}

// planProjectForWrite prepares cleanup without changing the live plan slices
// before the observed-state checkpoint succeeds.
func (o *Orchestrator) planProjectForWrite() *plan.Project {
	if o.Project == nil {
		return nil
	}
	desired := cloneDesiredProject(o.workspace.desired)
	desired.Models = append([]plan.Model(nil), desired.Models...)
	desired.Images = append([]plan.Image(nil), desired.Images...)
	ClearStagedOnDeploy(&desired, &state.Project{Models: o.StateProject.Models, Images: o.StateProject.Images})
	return &desired
}

func (o *Orchestrator) saveProjects() error {
	desired := o.planProjectForWrite()
	if err := repository.Checkpoint(o.projectRepository(), o.stateProjectForWrite(), desired, true); err != nil {
		return err
	}
	if desired != nil {
		if o.workspace != nil {
			o.workspace.desired = cloneDesiredProject(*desired)
		}
		o.Project.Assets.Models = desired.Models
		o.Project.Assets.Images = desired.Images
	}
	return nil
}

func (o *Orchestrator) persistStateOnFailure() error {
	return repository.Checkpoint(o.projectRepository(), o.stateProjectForWrite(), o.planProjectForWrite(), false)
}

// checkpointFailure retains both the operation failure and any failure to save
// its partial observed state, so callers can report and inspect either cause.
func (o *Orchestrator) checkpointFailure(operationErr error, description string) error {
	if err := o.persistStateOnFailure(); err != nil {
		return errors.Join(operationErr, fmt.Errorf("%s: %w", description, err))
	}
	return operationErr
}

// WriteObservedState checkpoints the current observed state without changing
// plan intent. In particular, it includes staging updates made since the
// orchestrator was constructed.
func (o *Orchestrator) WriteObservedState() error {
	return o.projectRepository().WriteState(o.stateProjectForWrite())
}

// providerForService selects the capability needed for service deployment.
func (o *Orchestrator) providerForService(_ types.Service) (ServiceProvider, error) {
	provider, ok := o.Providers[common.ProviderAWS]
	if !ok {
		return nil, fmt.Errorf("AWS provider not initialized")
	}
	return requireCapability[ServiceProvider](provider, "service deployment")
}

// providerForEndpoint selects the capability needed for endpoint deployment.
func (o *Orchestrator) providerForEndpoint(_ types.Service) (EndpointProvider, error) {
	provider, ok := o.Providers[common.ProviderAWS]
	if !ok {
		return nil, fmt.Errorf("AWS provider not initialized")
	}
	return requireCapability[EndpointProvider](provider, "endpoint deployment")
}

// networkDeploymentForService derives provider inputs from current observed state.
func (o *Orchestrator) networkDeploymentForService(_ types.Service) *NetworkDeployment {
	dep := o.networkDeploymentFromState(o.observedRuntimeNetwork())
	dep.RuntimeArtifacts = o.runtimeArtifactsByID()
	if o.StateProject.Provider.AWS != nil {
		dep.DockerHubCredentialsARN = o.StateProject.Provider.AWS.Secrets.DockerHub.CredentialsSecretARN
	}
	return dep
}

func (o *Orchestrator) runtimeArtifactsByID() map[string]NetworkRuntimeArtifact {
	return map[string]NetworkRuntimeArtifact{}
}

func (o *Orchestrator) serviceDeploymentFromState(service types.Service) *ServiceDeployment {
	dep := &ServiceDeployment{
		ServiceID:   service.ID,
		ServiceName: service.DisplayName(),
		Resources:   map[string]string{},
	}

	for i := range o.StateProject.Services {
		if o.StateProject.Services[i].ID != service.ID {
			continue
		}
		srv := o.StateProject.Services[i]
		if srv.AWS == nil || srv.AWS.DeployJournal == nil {
			return dep
		}
		res := srv.AWS.DeployJournal.Resources
		if res == nil {
			return dep
		}
		for k, v := range res {
			switch {
			case v.ARN != "":
				dep.Resources[k] = v.ARN
			case v.ID != "":
				dep.Resources[k] = v.ID
			case v.Name != "":
				dep.Resources[k] = v.Name
			}
		}
		return dep
	}

	return dep
}

func (o *Orchestrator) serviceFromStateOrPlan(planService types.Service) types.Service {
	if observed := findObservedRuntimeService(o.StateProject.Services, planService.ID); observed != nil {
		planService.State = observed.State
	}
	return serviceProviderSnapshot(planService)
}

// storeObservedService owns replacement and insertion of service state. Callers
// update the merged plan view separately where its intent or state must change.
func (o *Orchestrator) storeObservedService(service types.Service) {
	for i := range o.StateProject.Services {
		if o.StateProject.Services[i].ID == service.ID {
			o.StateProject.Services[i] = observedServiceFromRuntime(service)
			o.refreshServiceView(service.ID)
			return
		}
	}
	o.StateProject.Services = append(o.StateProject.Services, observedServiceFromRuntime(service))
	o.refreshServiceView(service.ID)
}

// refreshServiceView refreshes the derived service view without sharing
// mutable journal or reconciled-fact pointers with observed state.
func (o *Orchestrator) refreshServiceView(serviceID string) {
	if o.Project == nil || o.StateProject == nil {
		return
	}
	planned := findRuntimeService(o.Project.Services, serviceID)
	observed := findObservedRuntimeService(o.StateProject.Services, serviceID)
	if planned != nil && observed != nil {
		planned.State = serviceProviderSnapshot(*observed).State
	}
}

func (o *Orchestrator) markServiceJournalRunning(service types.Service, operation state.Operation, stepKey string) {
	o.journal.MarkServiceRunning(service, operation, stepKey)
	o.refreshServiceView(service.ID)
}

func (o *Orchestrator) updateServiceJournalFromStepEvent(serviceID string, operation state.Operation, event deployment.StepEvent) error {
	if err := o.journal.RecordServiceStepEvent(serviceID, operation, event); err != nil {
		return err
	}
	o.refreshServiceView(serviceID)
	return nil
}

func (o *Orchestrator) updateServiceStateAfterDeploy(planIndex int, service types.Service, deployment *ServiceDeployment) {
	updatedService := o.serviceFromStateOrPlan(o.Project.Services[planIndex])
	updatedService.OnDeploy = ""

	var prior *state.AWSDeployJournal
	var priorScaling *state.ServiceReconciledScaling
	if observed := findObservedRuntimeService(o.StateProject.Services, updatedService.ID); observed != nil {
		prior = observed.State.DeployJournal
		priorScaling = observed.State.ReconciledScaling
	}

	journal := successJournalFromPrior(
		prior,
		deployment.CreatedAt,
		state.OperationCreate,
		types.StepAWSServiceDeployComplete,
		deployment.UpdatedAt,
		mapServiceJournalResourcesFromDeployment(deployment, types.StepAWSServiceDeployComplete, state.ResourceStatusPresent, ""),
		string(state.ServiceStatusActive),
		priorJournalAttemptOnly,
	)

	updatedService.State.DeployJournal = journal
	updatedService.State.Status = state.ServiceStatusActive
	snap := servicescaling.ReconciledSnapshot(updatedService.Plan.Scaling, priorScaling)
	updatedService.State.ReconciledScaling = &snap
	loggingSnap := state.NewServiceReconciledLogging(updatedService.Plan.Logging)
	updatedService.State.ReconciledLogging = &loggingSnap

	if planIndex >= 0 && planIndex < len(o.Project.Services) {
		o.Project.Services[planIndex] = updatedService
		o.setDesiredServiceAction(updatedService.ID, updatedService.OnDeploy)
	}

	o.storeObservedService(updatedService)
}

func (o *Orchestrator) updateServiceStateFromPartialDeploy(service types.Service, deployment *ServiceDeployment) {
	if deployment == nil {
		return
	}

	stateIndex := -1
	for i := range o.StateProject.Services {
		if o.StateProject.Services[i].ID == service.ID {
			stateIndex = i
			break
		}
	}

	partialService := service
	if stateIndex >= 0 {
		partialService.State = observedServiceRuntime(o.StateProject.Services[stateIndex]).State
	}

	o.mergeServiceJournalResourcesFromDeployment(&partialService, deployment)

	o.storeObservedService(partialService)

}

// mergeServiceJournalResourcesFromDeployment overlays non-empty deployment resource
// handles into the service journal (used after bootstrap routing and partial deploys).
func (o *Orchestrator) mergeServiceJournalResourcesFromDeployment(srv *types.Service, deployment *ServiceDeployment) {
	if srv == nil || deployment == nil {
		return
	}
	mapped := mapServiceJournalResourcesFromDeployment(deployment, types.StepAWSServiceBootstrapListenerRuleCreate, state.ResourceStatusPresent, "")
	if len(mapped) == 0 {
		return
	}
	if srv.State.DeployJournal == nil {
		srv.State.DeployJournal = &state.AWSDeployJournal{
			Version:   1,
			Operation: state.OperationCreate,
			Status:    state.StatusRunning,
			Resources: mapped,
		}
		return
	}
	if srv.State.DeployJournal.Resources == nil {
		srv.State.DeployJournal.Resources = map[string]state.AWSDeployResource{}
	}
	for key, res := range mapped {
		srv.State.DeployJournal.Resources[key] = res
	}
}

func (o *Orchestrator) updateServiceStateAfterDeployFailure(service types.Service, cause error, journalDeployment *ServiceDeployment) {
	now := time.Now().UTC().Format(time.RFC3339)
	errMsg := "deploy failed"
	failedAt := types.StepAWSServiceDeployStart

	if cause != nil {
		errMsg = cause.Error()

		var stepErr *StepError
		if errors.As(cause, &stepErr) && stepErr != nil && stepErr.StepKey != "" {
			failedAt = stepErr.StepKey
		}
	}

	stateIndex := -1
	for i := range o.StateProject.Services {
		if o.StateProject.Services[i].ID == service.ID {
			stateIndex = i
			break
		}
	}

	failedService := service
	if stateIndex >= 0 {
		failedService = observedServiceRuntime(o.StateProject.Services[stateIndex])
	}

	attempt := 1
	startedAt := now
	if failedService.State.DeployJournal != nil {
		journal := failedService.State.DeployJournal
		if journal.Operation == state.OperationCreate && journal.Status == state.StatusRunning {
			if journal.Attempt > 0 {
				attempt = journal.Attempt
			}
			if journal.StartedAt != "" {
				startedAt = journal.StartedAt
			}
		} else if journal.Attempt > 0 {
			attempt = journal.Attempt + 1
		}
	}

	failedService.State.Status = state.ServiceStatusError

	// Preserve the accumulated steps from the step observer journal rather than
	// replacing it with a one-step summary. Only update the failure fields.
	existingJournal := failedService.State.DeployJournal
	steps := map[string]state.Step{
		failedAt: {
			Status:      state.StatusFailed,
			CompletedAt: now,
			Error:       errMsg,
		},
	}
	resources := map[string]state.AWSDeployResource{}
	if existingJournal != nil && len(existingJournal.Steps) > 0 {
		steps = existingJournal.Steps
		// Ensure the failed step entry reflects the failure (observer may have
		// only written the Running event before the error was returned).
		steps[failedAt] = state.Step{
			Status:      state.StatusFailed,
			CompletedAt: now,
			Error:       errMsg,
		}
	}
	if journalDeployment != nil {
		resources = mapServiceJournalResourcesFromDeployment(journalDeployment, failedAt, state.ResourceStatusPresent, "")
	} else if existingJournal != nil && len(existingJournal.Resources) > 0 {
		resources = existingJournal.Resources
	}
	failedService.State.DeployJournal = &state.AWSDeployJournal{
		Version:     1,
		Operation:   state.OperationCreate,
		Attempt:     attempt,
		Status:      state.StatusFailed,
		CurrentStep: failedAt,
		StartedAt:   startedAt,
		UpdatedAt:   now,
		Error:       errMsg,
		Steps:       steps,
		Resources:   resources,
	}

	o.storeObservedService(failedService)
}

func (o *Orchestrator) updateServiceStateAfterDeleteSuccess(serviceID string) {
	for i := range o.StateProject.Services {
		if o.StateProject.Services[i].ID == serviceID {
			o.StateProject.Services = append(o.StateProject.Services[:i], o.StateProject.Services[i+1:]...)
			return
		}
	}
}

func (o *Orchestrator) updateServiceStateAfterDeleteFailure(service types.Service, cause error, journalDeployment *ServiceDeployment) {
	now := time.Now().UTC().Format(time.RFC3339)
	errMsg := "delete failed"
	failedAt := types.StepAWSServiceDeleteStart

	if cause != nil {
		errMsg = cause.Error()

		var stepErr *StepError
		if errors.As(cause, &stepErr) && stepErr != nil && stepErr.StepKey != "" {
			failedAt = stepErr.StepKey
		}
	}

	stateIndex := -1
	for i := range o.StateProject.Services {
		if o.StateProject.Services[i].ID == service.ID {
			stateIndex = i
			break
		}
	}

	failedService := service
	if stateIndex >= 0 {
		failedService = observedServiceRuntime(o.StateProject.Services[stateIndex])
	}

	failedService.OnDeploy = ""

	attempt := 1
	startedAt := now
	if failedService.State.DeployJournal != nil {
		journal := failedService.State.DeployJournal
		if journal.Operation == state.OperationDelete && journal.Status == state.StatusRunning {
			if journal.Attempt > 0 {
				attempt = journal.Attempt
			}
			if journal.StartedAt != "" {
				startedAt = journal.StartedAt
			}
		} else if journal.Attempt > 0 {
			attempt = journal.Attempt + 1
		}
	}

	failedService.State.Status = state.ServiceStatusError

	existingJournal := failedService.State.DeployJournal
	steps := map[string]state.Step{
		failedAt: {
			Status:      state.StatusFailed,
			CompletedAt: now,
			Error:       errMsg,
		},
	}
	resources := map[string]state.AWSDeployResource{}
	if existingJournal != nil && len(existingJournal.Steps) > 0 {
		steps = existingJournal.Steps
		steps[failedAt] = state.Step{
			Status:      state.StatusFailed,
			CompletedAt: now,
			Error:       errMsg,
		}
	}
	if journalDeployment != nil {
		resources = mapServiceJournalResourcesFromDeployment(journalDeployment, failedAt, state.ResourceStatusError, errMsg)
	} else if existingJournal != nil && len(existingJournal.Resources) > 0 {
		resources = existingJournal.Resources
	}

	failedService.State.DeployJournal = &state.AWSDeployJournal{
		Version:     1,
		Operation:   state.OperationDelete,
		Attempt:     attempt,
		Status:      state.StatusFailed,
		CurrentStep: failedAt,
		StartedAt:   startedAt,
		UpdatedAt:   now,
		Error:       errMsg,
		Steps:       steps,
		Resources:   resources,
	}

	o.storeObservedService(failedService)
}

func (o *Orchestrator) updatePlanAfterServiceDeleteSuccess(deletedServiceIDs map[string]struct{}) {
	if len(deletedServiceIDs) == 0 {
		return
	}

	remaining := make([]types.Service, 0, len(o.Project.Services))
	for _, srv := range o.Project.Services {
		if _, deleted := deletedServiceIDs[srv.ID]; deleted {
			continue
		}

		remaining = append(remaining, srv)
	}

	o.Project.Services = remaining
	if o.workspace != nil {
		o.workspace.desired.Services = removePlanAssetsByID(o.workspace.desired.Services, deletedServiceIDs, func(s plan.Service) string { return s.ID })
	}
}

// observedRuntimeNetwork creates a provider-facing projection without sharing state.
func (o *Orchestrator) observedRuntimeNetwork() *types.Network {
	if o.StateProject == nil || (o.StateProject.Network.Status == "" && o.StateProject.Network.AWS == nil) {
		return nil
	}
	snapshot := networkProviderSnapshot(types.Network{State: repository.RuntimeNetworkState(o.StateProject.Network)})
	return &snapshot
}

func observedServiceRuntime(observed state.Service) types.Service {
	return repository.ServiceFromState(observed)
}
func observedServiceFromRuntime(service types.Service) state.Service {
	return repository.StateFromService(service)
}
func findObservedRuntimeService(services []state.Service, id string) *types.Service {
	for _, service := range services {
		if service.ID == id {
			result := observedServiceRuntime(service)
			return &result
		}
	}
	return nil
}

// BuildExecutionPlan derives a runtime baseline and commits only audit readiness.
func (o *Orchestrator) BuildExecutionPlan(opts planner.ExecutionPlanOptions) (*planner.ExecutionPlan, error) {
	baseline := repository.RuntimeFromState(cloneObservedProject(*o.StateProject))
	result, err := planner.BuildExecutionPlan(o.Project, &baseline, opts)
	if err != nil {
		return nil, err
	}
	if baseline.Network != nil && baseline.Network.State.AWS != nil && o.StateProject.Network.AWS != nil {
		readiness := baseline.Network.State.AWS.Foundation.Readiness
		o.StateProject.Network.AWS.Foundation.Readiness = state.NetworkFoundationReadiness{PublicRouting: readiness.PublicRouting, UpdatedAt: readiness.UpdatedAt}
	}
	return result, nil
}

func (o *Orchestrator) RuntimeObservedProject() *types.Project {
	result := repository.RuntimeFromState(cloneObservedProject(*o.StateProject))
	return &result
}
