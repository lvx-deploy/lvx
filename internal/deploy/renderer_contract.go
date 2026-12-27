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
	"time"

	"lvx-deploy/internal/clioutput"
	"lvx-deploy/internal/deploy/deployment"
	"lvx-deploy/internal/deploy/render"
	"lvx-deploy/internal/servicescaling"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

// DeployRenderer is the output boundary used by deployment orchestration.
type DeployRenderer interface {
	PrintCommandHeader(projectName, projectID string, entries []clioutput.HeaderEntry)
	DeployWatchDetached() bool
	DryRun() bool
	EndASGDeleteWatchAfterUserDetach()
	EndBootstrapWatchAfterUserDetach()
	EndFailedDeployment()
	EndImageBuildWatchFailed()
	EndServiceASGDeleteWatch()
	EndServiceBootstrapWatch()
	EndServiceBootstrapWatchFailed()
	EndStagingWatch()
	EndStagingWatchAfterUserDetach()
	EndStagingWatchFailed()
	Footer(workStillInFlight bool)
	Header()
	ImageBuildWatchIsReconnect(stateImages []state.Image, building []plan.Image) bool
	ModelStagingWorkerLaunchHooks() *deployment.ModelStagingWorkerLaunchHooks
	OnASGDeleteComplete()
	OnASGDeleteDetached(count int)
	OnASGDeleteFailed(message string)
	OnAuthManifestSync(serviceCount int)
	OnAuthManifestSyncComplete()
	OnBootstrapComplete()
	OnBootstrapDetached(count int)
	OnBootstrapFailed(message string)
	OnDeleteStart(name string)
	OnDeleteSuccess(name string)
	OnDeployStart(action common.Action)
	OnDeploySuccess(action common.Action)
	OnDeploymentStart()
	OnDockerHubCredentialsDeleteComplete()
	OnDockerHubCredentialsDeleteStart()
	OnDockerHubCredentialsDeployComplete()
	OnDockerHubCredentialsDeployStart()
	OnEndpointDeleteStart(endpointName, endpointID string)
	OnEndpointDeleteStepEvent(event deployment.StepEvent)
	OnEndpointDeleteSuccess(endpointName string)
	OnEndpointDeployStart(endpointName, endpointID string, action common.Action)
	OnEndpointDeploySuccess(endpointName string, info deployment.EndpointDeploySuccessInfo, action common.Action)
	OnEndpointStepEvent(event deployment.StepEvent)
	OnEndpointWaiting(endpointName string, deployment *EndpointDeployment)
	OnHuggingFaceCredentialsDeleteComplete()
	OnHuggingFaceCredentialsDeleteStart()
	OnHuggingFaceCredentialsDeployComplete()
	OnHuggingFaceCredentialsDeployStart()
	OnImageBuildPartialFailure(stateImages []state.Image, building []plan.Image, imageNames map[string]string)
	OnImageBuildsAlreadyComplete(images []state.Image, building []plan.Image, names map[string]string)
	OnImageInstanceSizingHint(msg clioutput.Message)
	OnImageDeleteStart(imageName, imageID string)
	OnImageDeleteSuccess(imageName string)
	OnImageStepEvent(event deployment.StepEvent)
	OnKeyDeleteStart(keyName, keyID string)
	OnKeyDeleteSuccess(keyName string)
	OnKeyDeployDeferred(keyName, reason string)
	OnKeyDeployStart(keyName, keyID string)
	OnKeyDeploySuccess(info deployment.KeyDeploySuccessInfo)
	OnKeyRotateStart(keyName, keyID string)
	OnKeyStepEvent(event deployment.StepEvent)
	OnLvxAuthArchUploadComplete(arch string)
	OnLvxAuthArchUploadStart(arch string)
	OnModelDeleteStart(modelName, modelID string)
	OnModelDeleteSuccess(modelName, modelID string)
	OnModelStepEvent(event deployment.StepEvent)
	OnNetworkEdgeDeleteComplete()
	OnNetworkEdgeDeleteStart(_ string)
	OnNetworkEdgeStart(action common.Action)
	OnNetworkFoundationComplete(action common.Action)
	OnProjectLocalPurged()
	OnProjectShellDeleteStart()
	OnProjectShellDeleteSuccess()
	OnProjectShellStepEvent(event deployment.StepEvent)
	OnProjectStorageDeployComplete()
	OnProjectStorageDeployStart()
	OnServiceDeleteFinalize(serviceName string)
	OnServiceDeleteStart(serviceName, serviceID string)
	OnServiceDeleteStepEvent(event deployment.StepEvent)
	OnServiceDeleteSuccess(serviceName string)
	OnServiceDeployStart(serviceName, serviceID string, action common.Action)
	OnServiceDeploySuccess(serviceName string, info deployment.ServiceDeploySuccessInfo, action common.Action)
	OnServiceProvisioned(serviceName string, action common.Action, scalingChange servicescaling.UpdateChangeKind)
	OnServiceStepEventLabeled(serviceName string, event deployment.StepEvent)
	OnServiceWaiting(serviceName, reason string)
	OnServicesProvisionParallel(count int)
	OnStagingComplete()
	OnStagingPartialFailure(modelQueue *common.StagingQueue, modelNames map[string]string)
	OnStepEvent(event deployment.StepEvent)
	SetDryRun(enabled bool)
	SetFirstPhaseAfterSession(v bool)
	SimulateEndpointStep(stepKey, stepName string)
	SimulateGenericStep(stepKey, stepName string)
	SimulateImageStep(stepKey, stepName string)
	SimulateKeyStep(stepKey, stepName string)
	SimulateLvxAuthUpload(architectures []string)
	SimulateModelStep(stepKey, stepName string)
	SimulateNetworkStep(stepKey, stepName string)
	SimulateImageBuildStep(imageID, imageName, stepName string)
	SimulateServiceStep(serviceName, stepKey, stepName string)
	StartDeployment(startedAt time.Time, elapsedQualifier string)
	StartImageBuildWatch(reconnect bool)
	StartModelStagingWatch()
	StartServiceASGDeleteWatch()
	StartServiceBootstrapWatch()
	TrackDeferredKey(action deployment.DeferredKeyAction)
	TrackPendingEndpoint(action deployment.PendingEndpointAction)
	UpdateImageBuildWatch(stateImages []state.Image, building []plan.Image, names map[string]string)
	UpdateModelStagingWatch(queue *common.StagingQueue, names map[string]string)
	UpdateServiceASGDeleteWatch(statuses []deployment.ServiceASGDeletionStatus)
	UpdateServiceBootstrapWatch(statuses []deployment.ServiceBootstrapStatus)
	Verbose() bool
}

var _ DeployRenderer = (*render.Renderer)(nil)
