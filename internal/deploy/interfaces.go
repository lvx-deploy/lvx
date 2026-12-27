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

	"lvx-deploy/internal/deploy/deployment"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

// CloudProvider identifies a registered provider. Deployment paths request
// individual capabilities only when their work requires them.
type CloudProvider interface {
	Name() string
}

// NetworkProvider creates deployers for the project network.
type NetworkProvider interface {
	NetworkDeployer(network types.Network) NetworkDeployer
}

// ServiceProvider creates workload service deployers.
type ServiceProvider interface {
	ServiceDeployer(service types.Service) ServiceDeployer
}

// EndpointProvider creates endpoint routing deployers.
type EndpointProvider interface {
	EndpointDeployer(endpoint types.Endpoint, service types.Service) EndpointDeployer
}

// ProjectStorageProvider ensures project staging storage exists.
type ProjectStorageProvider interface {
	EnsureProjectStagingBucket(ctx context.Context) (bucketName, accountID string, err error)
}

// CredentialsProvider reconciles project credentials and runtime cache access.
type CredentialsProvider interface {
	EnsureDockerHubSecret(ctx context.Context) (arn string, err error)
	EnsureRuntimePullThroughCacheRule(ctx context.Context, credentialsARN string, refresh bool) error
	DeleteDockerHubSecret(ctx context.Context) error
	EnsureHuggingFaceSecret(ctx context.Context) (arn string, err error)
	DeleteHuggingFaceSecret(ctx context.Context) error
}

// KeyProvider creates, rotates, and deletes API keys.
type KeyProvider interface {
	DeployKey(ctx context.Context, key types.Key, observer KeyDeployStepObserver) (*KeyDeployment, error)
	DeleteKey(ctx context.Context, key types.Key, observer KeyDeployStepObserver) error
	RotateKey(ctx context.Context, key types.Key, observer KeyDeployStepObserver) (*KeyDeployment, error)
}

// AuthManifestProvider synchronizes per-service authentication manifests.
type AuthManifestProvider interface {
	SyncServiceAuthManifests(ctx context.Context, bucket string, manifests map[string]common.ServiceAuthManifest) error
}

// ModelStagingProvider manages project model staging workers.
type ModelStagingProvider interface {
	EnsureModelStagingQueue(ctx context.Context, bucket, stagingSubnetID string, models []plan.Model, stateModels []state.Model, existingInfra *state.WorkerInfra, opts *StagingQueueOptions) (*common.StagingQueue, *state.WorkerInfra, error)
}

// ImageBuildProvider manages project image build workers.
type ImageBuildProvider interface {
	EnsureImageBuilds(ctx context.Context, bucket, stagingSubnetID, dockerHubSecret string, images []plan.Image, stateImages []state.Image, stateModels []state.Model, existingInfra *state.WorkerInfra, opts *ImageBuildOptions) ([]state.Image, *state.WorkerInfra, error)
}

// StagingReconciler refreshes observed project staging state.
type StagingReconciler interface {
	ReconcileProjectStaging(ctx context.Context, state *state.Project) error
}

// StagingDrainer stops project staging workers for teardown.
type StagingDrainer interface {
	DrainStagingWorkers(ctx context.Context, state *state.Project) error
}

// ModelDeleteProvider deletes staged model artifacts.
type ModelDeleteProvider interface {
	DeleteModel(context.Context, state.Model, string, ModelDeleteStepObserver) error
}

// ImageDeleteProvider deletes launch images and build artifacts.
type ImageDeleteProvider interface {
	DeleteImage(context.Context, state.Image, string, string, ImageDeleteStepObserver) error
}

// ProjectShellDeleteProvider tears down the project-scoped shell.
type ProjectShellDeleteProvider interface {
	DeleteProjectShell(ctx context.Context, stateProj *state.Project, observer ProjectShellDeleteStepObserver) error
}

// LvxAuthBinaryOutcome is the deploy-time result of ensuring auth sidecar
// binaries in the project staging bucket.
type LvxAuthBinaryOutcome string

const (
	// LvxAuthBinaryUnchanged means S3 already had matching content hashes.
	LvxAuthBinaryUnchanged LvxAuthBinaryOutcome = "unchanged"
	// LvxAuthBinaryCreated means binaries were uploaded and none existed before (first bake).
	LvxAuthBinaryCreated LvxAuthBinaryOutcome = "created"
	// LvxAuthBinaryUpdated means at least one arch was replaced with a new content hash.
	LvxAuthBinaryUpdated LvxAuthBinaryOutcome = "updated"
)

// LvxAuthBinaryResult reports whether auth sidecar binaries were uploaded for launch image bake.
type LvxAuthBinaryResult struct {
	Bucket  string
	Outcome LvxAuthBinaryOutcome
	// Skipped is true when Outcome is Unchanged (kept for older call sites).
	Skipped bool
}

// LvxAuthUploadHooks reports per-arch lvx-auth upload progress during image build prep.
type LvxAuthUploadHooks struct {
	OnArchUploadStart    func(arch string)
	OnArchUploadComplete func(arch string)
}

// ImageBuildOptions controls per-image build worker launch behavior.
type ImageBuildOptions struct {
	// LaunchWorkers, when true, launches an EC2 worker for each image that needs building.
	LaunchWorkers bool
	// LvxAuthUpload, when set, receives live progress while sidecar binaries are built and uploaded.
	LvxAuthUpload *LvxAuthUploadHooks
}

// DefaultImageBuildOptions returns options with worker launch enabled.
func DefaultImageBuildOptions() *ImageBuildOptions {
	return &ImageBuildOptions{LaunchWorkers: true}
}

// StagingQueueOptions controls staging queue worker behavior.
type StagingQueueOptions struct {
	// LaunchWorker, when true, launches an EC2 worker if tasks are queued and none is running.
	LaunchWorker bool
	// WorkerLaunch, when set, receives progress while a model staging worker is launched.
	WorkerLaunch *deployment.ModelStagingWorkerLaunchHooks
}

// DefaultStagingQueueOptions returns options with worker launch enabled.
func DefaultStagingQueueOptions() *StagingQueueOptions {
	return &StagingQueueOptions{LaunchWorker: true}
}

// NetworkDeployer handles infrastructure deployment.
type NetworkDeployer interface {
	Deploy(ctx context.Context) (*NetworkDeployment, error)
	DeployFoundation(ctx context.Context) (*NetworkDeployment, error)
	FoundationRepairNeeded(ctx context.Context) (bool, error)
	DeployEdge(ctx context.Context, existing *NetworkDeployment) (*NetworkDeployment, error)
	DeleteEdge(ctx context.Context, deployment *NetworkDeployment) error
	Delete(ctx context.Context, deployment *NetworkDeployment) error
}

// NetworkDeployStepObserver receives per-step execution updates during network deploy.
type NetworkDeployStepObserver = deployment.NetworkDeployStepObserver

// StepObservableNetworkDeployer is an optional extension for deployers that emit step progress.
type StepObservableNetworkDeployer interface {
	SetDeployStepObserver(observer NetworkDeployStepObserver)
}

// NetworkDeploymentSnapshotter returns the deployer's in-memory AWS-validated resource snapshot.
type NetworkDeploymentSnapshotter interface {
	SnapshotDeployment() *NetworkDeployment
}

// ServiceDeployStepObserver is called by the deployer for each step transition.
type ServiceDeployStepObserver = deployment.ServiceDeployStepObserver

// StepObservableServiceDeployer is an optional extension for service deployers that emit step progress.
type StepObservableServiceDeployer interface {
	SetDeployStepObserver(observer ServiceDeployStepObserver)
}

// ServiceDeploymentSnapshotter returns the deployer's in-memory AWS-validated resource snapshot.
type ServiceDeploymentSnapshotter interface {
	SnapshotDeployment() *ServiceDeployment
}

// ServiceDeployMode controls which deploy steps the service deployer runs.
type ServiceDeployMode = deployment.ServiceDeployMode

const (
	ServiceDeployModeFull                 = deployment.ServiceDeployModeFull
	ServiceDeployModeProvisionOnly        = deployment.ServiceDeployModeProvisionOnly
	ServiceDeployModeBootstrapOnly        = deployment.ServiceDeployModeBootstrapOnly
	ServiceDeployModeBootstrapRoutingOnly = deployment.ServiceDeployModeBootstrapRoutingOnly
)

// ServiceDeleteMode controls which delete steps the service deployer runs.
type ServiceDeleteMode = deployment.ServiceDeleteMode

const (
	ServiceDeleteModeFull        = deployment.ServiceDeleteModeFull
	ServiceDeleteModeInitiateASG = deployment.ServiceDeleteModeInitiateASG
)

// ConfigurableServiceDeployer is an optional extension for setting deploy/delete mode per invocation.
type ConfigurableServiceDeployer interface {
	SetDeployMode(mode ServiceDeployMode)
	SetDeleteMode(mode ServiceDeleteMode)
}

// EndpointDeployMode controls which endpoint deploy steps run in a single invocation.
type EndpointDeployMode = deployment.EndpointDeployMode

const (
	EndpointDeployModeFull             = deployment.EndpointDeployModeFull
	EndpointDeployModeBootstrapRouting = deployment.EndpointDeployModeBootstrapRouting
	EndpointDeployModePreServiceRewire = deployment.EndpointDeployModePreServiceRewire
)

// ConfigurableEndpointDeployer is an optional extension for setting deploy mode per invocation.
type ConfigurableEndpointDeployer interface {
	SetDeployMode(mode EndpointDeployMode)
}

// ImageDeleteStepObserver receives image delete step transitions.
type ImageDeleteStepObserver func(event deployment.StepEvent) error

// ModelDeleteStepObserver receives model delete step transitions.
type ModelDeleteStepObserver func(event deployment.StepEvent) error

// ProjectShellDeleteStepObserver receives project shell delete step transitions.
type ProjectShellDeleteStepObserver func(event deployment.StepEvent) error

// ServiceDeployer handles application service deployment.
type ServiceDeployer interface {
	Deploy(ctx context.Context, network *NetworkDeployment) (*ServiceDeployment, error)
	Delete(ctx context.Context, deployment *ServiceDeployment) error
}

// ServiceTargetHealthSnapshot summarizes ELB target health for bootstrap watch UI.
type ServiceTargetHealthSnapshot = deployment.ServiceTargetHealthSnapshot

// ServiceBootstrapHealthChecker is an optional CloudProvider extension for polling
// target group health during the bootstrap watch phase.
type ServiceBootstrapHealthChecker interface {
	CheckServiceBootstrapHealth(ctx context.Context, region, targetGroupARN string) (ServiceTargetHealthSnapshot, error)
}

// ServiceASGDeletionSnapshot summarizes ASG teardown progress for the delete watch UI.
type ServiceASGDeletionSnapshot = deployment.ServiceASGDeletionSnapshot

// ServiceASGDeletionChecker is an optional CloudProvider extension for polling
// ASG deletion during the multi-service teardown watch phase.
type ServiceASGDeletionChecker interface {
	CheckServiceASGDeletion(ctx context.Context, region, asgName, securityGroupID string) (ServiceASGDeletionSnapshot, error)
}

// ServiceWaitPolicy controls whether deploy blocks on service bootstrap after
// provision and on ASG teardown during service delete.
type ServiceWaitPolicy int

const (
	// ServiceWaitAuto waits when stdin is a TTY (any service count; Enter detaches).
	ServiceWaitAuto ServiceWaitPolicy = iota
	// ServiceWaitAlways blocks until bootstrap/ASG teardown completes or times out.
	ServiceWaitAlways
	// ServiceWaitNever detaches after provision / ASG delete initiation.
	ServiceWaitNever
)

// EndpointDeployStepObserver is called by the deployer for each step transition.
type EndpointDeployStepObserver = deployment.EndpointDeployStepObserver

// KeyDeployStepObserver is called by the deployer for each key step transition.
type KeyDeployStepObserver func(event deployment.StepEvent) error

// KeyDeployment contains metadata about a deployed API key secret.
type KeyDeployment struct {
	SecretARN string `json:"secret_arn"`
	Token     string `json:"token,omitempty"`
}

// StepObservableEndpointDeployer is an optional extension for endpoint deployers that emit step progress.
type StepObservableEndpointDeployer interface {
	SetDeployStepObserver(observer EndpointDeployStepObserver)
}

// NetworkBindingEndpointDeployer is an optional extension for endpoint deployers that
// mutate shared network edge state (certificates, HTTPS listener) during deploy.
type NetworkBindingEndpointDeployer interface {
	BindNetwork(network *types.Network)
}

// EndpointDeploymentSnapshotter returns the deployer's in-memory AWS-validated resource snapshot.
type EndpointDeploymentSnapshotter interface {
	SnapshotDeployment() *EndpointDeployment
}

// EndpointDeployer handles API endpoint deployment.
type EndpointDeployer interface {
	Deploy(ctx context.Context, network *NetworkDeployment) (*EndpointDeployment, error)
	Delete(ctx context.Context, deployment *EndpointDeployment) error
}

// NetworkDeployment contains metadata about the deployed network infrastructure.
type NetworkDeployment = deployment.NetworkDeployment

// NetworkModelArtifact describes a staged model artifact discoverable by ID.
type NetworkModelArtifact = deployment.NetworkModelArtifact

// NetworkRuntimeArtifact describes a project-level pre-warmed runtime cache entry.
type NetworkRuntimeArtifact = deployment.NetworkRuntimeArtifact

// ServiceDeployment contains metadata about a deployed service.
type ServiceDeployment = deployment.ServiceDeployment

// EndpointDeployment contains metadata about a deployed endpoint.
type EndpointDeployment = deployment.EndpointDeployment

// EndpointDNSInstructions carries user-facing DNS records required to continue deploy.
type EndpointDNSInstructions = deployment.EndpointDNSInstructions

// EndpointWaiting is returned (via errors.As) when deploy successfully soft-stopped
// waiting on an external dependency. Deploy returns (deployment, nil) after handling it;
// callers should not treat it as a hard failure.
type EndpointWaiting = deployment.EndpointWaiting

// StepError captures a deployment failure with a canonical step key.
type StepError = deployment.StepError
