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

package clioutput

import (
	"maps"
)

const planFileName = "lvx-plan.yaml"

const (
	SuccessProjectCreated        = "SUCCESS_PROJECT_CREATED"
	SuccessProjectEdited         = "SUCCESS_PROJECT_EDITED"
	SuccessBootstrapBound        = "SUCCESS_BOOTSTRAP_BOUND"
	SuccessBootstrapAlreadyBound = "SUCCESS_BOOTSTRAP_ALREADY_BOUND"
)

const (
	OKProjectDeleted  = "OK_PROJECT_DELETED"
	OKProjectRestored = "OK_PROJECT_RESTORED"
)

const (
	OKNetworkAdded    = "OK_NETWORK_ADDED"
	OKNetworkEdited   = "OK_NETWORK_EDITED"
	OKNetworkDeleted  = "OK_NETWORK_DELETED"
	OKNetworkRemoved  = "OK_NETWORK_REMOVED"
	OKNetworkRestored = "OK_NETWORK_RESTORED"

	OKCredentialDockerHubAdded       = "OK_CREDENTIAL_DOCKERHUB_ADDED"
	OKCredentialDockerHubEdited      = "OK_CREDENTIAL_DOCKERHUB_EDITED"
	OKCredentialDockerHubRefreshed   = "OK_CREDENTIAL_DOCKERHUB_REFRESHED"
	OKCredentialDockerHubDeleted     = "OK_CREDENTIAL_DOCKERHUB_DELETED"
	OKCredentialDockerHubRestored    = "OK_CREDENTIAL_DOCKERHUB_RESTORED"
	OKCredentialHuggingFaceAdded     = "OK_CREDENTIAL_HUGGINGFACE_ADDED"
	OKCredentialHuggingFaceRefreshed = "OK_CREDENTIAL_HUGGINGFACE_REFRESHED"
	OKCredentialHuggingFaceDeleted   = "OK_CREDENTIAL_HUGGINGFACE_DELETED"
	OKCredentialHuggingFaceRestored  = "OK_CREDENTIAL_HUGGINGFACE_RESTORED"

	OKModelAdded    = "OK_MODEL_ADDED"
	OKModelEdited   = "OK_MODEL_EDITED"
	OKModelDeleted  = "OK_MODEL_DELETED"
	OKModelRemoved  = "OK_MODEL_REMOVED"
	OKModelRestored = "OK_MODEL_RESTORED"

	OKRuntimeAdded    = "OK_RUNTIME_ADDED"
	OKRuntimeEdited   = "OK_RUNTIME_EDITED"
	OKRuntimeDeleted  = "OK_RUNTIME_DELETED"
	OKRuntimeRemoved  = "OK_RUNTIME_REMOVED"
	OKRuntimeRestored = "OK_RUNTIME_RESTORED"

	OKImageAdded    = "OK_IMAGE_ADDED"
	OKImageEdited   = "OK_IMAGE_EDITED"
	OKImageDeleted  = "OK_IMAGE_DELETED"
	OKImageRemoved  = "OK_IMAGE_REMOVED"
	OKImageRestored = "OK_IMAGE_RESTORED"

	OKServiceAdded    = "OK_SERVICE_ADDED"
	OKServiceEdited   = "OK_SERVICE_EDITED"
	OKServiceDeleted  = "OK_SERVICE_DELETED"
	OKServiceRemoved  = "OK_SERVICE_REMOVED"
	OKServiceRestored = "OK_SERVICE_RESTORED"

	OKEndpointAdded    = "OK_ENDPOINT_ADDED"
	OKEndpointEdited   = "OK_ENDPOINT_EDITED"
	OKEndpointDeleted  = "OK_ENDPOINT_DELETED"
	OKEndpointRemoved  = "OK_ENDPOINT_REMOVED"
	OKEndpointRestored = "OK_ENDPOINT_RESTORED"

	OKKeyAdded    = "OK_KEY_ADDED"
	OKKeyEdited   = "OK_KEY_EDITED"
	OKKeyDeleted  = "OK_KEY_DELETED"
	OKKeyRemoved  = "OK_KEY_REMOVED"
	OKKeyRestored = "OK_KEY_RESTORED"
	OKKeyRotated  = "OK_KEY_ROTATED"
)

const (
	InfoAuditPruneAllHint           = "INFO_AUDIT_PRUNE_ALL_HINT"
	InfoAuditPruneComponentHint     = "INFO_AUDIT_PRUNE_COMPONENT_HINT"
	InfoAuditStaleJournalDeployHint = "INFO_AUDIT_STALE_JOURNAL_DEPLOY_HINT"

	InfoCascadePlannedSummary = "INFO_CASCADE_PLANNED_SUMMARY"

	InfoComponentNoLongerPlannedDelete = "INFO_COMPONENT_NO_LONGER_PLANNED_DELETE"
	InfoComponentNotPlannedDelete      = "INFO_COMPONENT_NOT_PLANNED_DELETE"

	InfoCredentialDockerHubAddFirst               = "INFO_CREDENTIAL_DOCKERHUB_ADD_FIRST"
	InfoCredentialDockerHubAlreadyConfigured      = "INFO_CREDENTIAL_DOCKERHUB_ALREADY_CONFIGURED"
	InfoCredentialDockerHubAlreadyPlannedDelete   = "INFO_CREDENTIAL_DOCKERHUB_ALREADY_PLANNED_DELETE"
	InfoCredentialDockerHubNotConfigured          = "INFO_CREDENTIAL_DOCKERHUB_NOT_CONFIGURED"
	InfoCredentialDockerHubPlannedDelete          = "INFO_CREDENTIAL_DOCKERHUB_PLANNED_DELETE"
	InfoCredentialEnvHint                         = "INFO_CREDENTIAL_ENV_HINT"
	InfoCredentialRefreshAlreadyPlanned           = "INFO_CREDENTIAL_REFRESH_ALREADY_PLANNED"
	InfoCredentialRefreshPendingCreate            = "INFO_CREDENTIAL_REFRESH_PENDING_CREATE"
	InfoCredentialHuggingFaceAlreadyConfigured    = "INFO_CREDENTIAL_HUGGINGFACE_ALREADY_CONFIGURED"
	InfoCredentialHuggingFaceAlreadyPlannedDelete = "INFO_CREDENTIAL_HUGGINGFACE_ALREADY_PLANNED_DELETE"
	InfoCredentialHuggingFaceNotConfigured        = "INFO_CREDENTIAL_HUGGINGFACE_NOT_CONFIGURED"

	InfoDryRun              = "INFO_DRY_RUN"
	InfoDryRunPlanLocalOnly = "INFO_DRY_RUN_PLAN_LOCAL_ONLY"

	InfoEndpointAuthRequiredHint          = "INFO_ENDPOINT_AUTH_REQUIRED_HINT"
	InfoEndpointCustomHostnameHint        = "INFO_ENDPOINT_CUSTOM_HOSTNAME_HINT"
	InfoEndpointCustomHostnameUnsupported = "INFO_ENDPOINT_CUSTOM_HOSTNAME_UNSUPPORTED"
	InfoEndpointDNSRequired               = "INFO_ENDPOINT_DNS_REQUIRED"
	InfoEndpointDNSValidationRequired     = "INFO_ENDPOINT_DNS_VALIDATION_REQUIRED"
	InfoEndpointDNSValidationWaiting      = "INFO_ENDPOINT_DNS_VALIDATION_WAITING"
	InfoEndpointDNSWaiting                = "INFO_ENDPOINT_DNS_WAITING"
	InfoEndpointHTTPOnlyNotice            = "INFO_ENDPOINT_HTTP_ONLY_NOTICE"
	InfoEndpointPendingActionsFooter      = "INFO_ENDPOINT_PENDING_ACTIONS_FOOTER"
	InfoEndpointPublicHint                = "INFO_ENDPOINT_PUBLIC_HINT"
	InfoEndpointServiceRetargetHint       = "INFO_ENDPOINT_SERVICE_RETARGET_HINT"

	InfoGeneric = "INFO_GENERIC"

	InfoImageBuildHint                  = "INFO_IMAGE_BUILD_HINT"
	InfoImageBuildLogs                  = "INFO_IMAGE_BUILD_LOGS"
	InfoImageConsoleLink                = "INFO_IMAGE_CONSOLE_LINK"
	InfoImageDeployPipelineHint         = "INFO_IMAGE_DEPLOY_PIPELINE_HINT"
	InfoInferenceUnsupportedCleanupOnly = "INFO_INFERENCE_UNSUPPORTED_CLEANUP_ONLY"

	InfoKeyRotateImmediateSwap = "INFO_KEY_ROTATE_IMMEDIATE_SWAP"

	InfoNetworkAlreadyConfigured             = "INFO_NETWORK_ALREADY_CONFIGURED"
	InfoNetworkAlreadyPlannedDelete          = "INFO_NETWORK_ALREADY_PLANNED_DELETE"
	InfoNetworkDeleteDeployHint              = "INFO_NETWORK_DELETE_DEPLOY_HINT"
	InfoNetworkDeleteStagingWorkersHint      = "INFO_NETWORK_DELETE_STAGING_WORKERS_HINT"
	InfoNetworkEdgeAlreadyAdded              = "INFO_NETWORK_EDGE_ALREADY_ADDED"
	InfoNetworkEdgeAlreadyRemoved            = "INFO_NETWORK_EDGE_ALREADY_REMOVED"
	InfoNetworkEdgeEgressNATModeChanged      = "INFO_NETWORK_EDGE_NAT_MODE_CHANGED"
	InfoNetworkEdgeEgressNATModeDisabledHint = "INFO_NETWORK_EDGE_NAT_MODE_DISABLED_HINT"
	InfoNetworkEdgeEgressNATSingleCrossAZ    = "INFO_NETWORK_EDGE_NAT_SINGLE_CROSS_AZ"
	InfoNetworkEdgeNATModeAlready            = "INFO_NETWORK_EDGE_NAT_MODE_ALREADY"
	InfoNetworkNotConfigured                 = "INFO_NETWORK_NOT_CONFIGURED"
	InfoNetworkNotConfiguredInPlan           = "INFO_NETWORK_NOT_CONFIGURED_IN_PLAN"
	InfoNetworkZoneCountEdgeDeployHint       = "INFO_NETWORK_ZONE_COUNT_EDGE_DEPLOY_HINT"

	InfoPlanApplyDeployHint         = "INFO_PLAN_APPLY_DEPLOY_HINT"
	InfoPlanDeployHint              = "INFO_PLAN_DEPLOY_HINT"
	InfoPlanDiffPartialCoverage     = "INFO_PLAN_DIFF_PARTIAL_COVERAGE"
	InfoPlanDiffModelStagingGrouped = "INFO_PLAN_DIFF_MODEL_STAGING_GROUPED"
	InfoPlanReviewHint              = "INFO_PLAN_REVIEW_HINT"

	InfoProjectAlreadyPlannedDelete  = "INFO_PROJECT_ALREADY_PLANNED_DELETE"
	InfoProjectDeleteDeployHint      = "INFO_PROJECT_DELETE_DEPLOY_HINT"
	InfoProjectExists                = "INFO_PROJECT_EXISTS"
	InfoProjectInitCommitHint        = "INFO_PROJECT_INIT_COMMIT_HINT"
	InfoProjectNoLongerPlannedDelete = "INFO_PROJECT_NO_LONGER_PLANNED_DELETE"
	InfoProjectNotPlannedDelete      = "INFO_PROJECT_NOT_PLANNED_DELETE"

	InfoPrunePendingAsyncHint   = "INFO_PRUNE_PENDING_ASYNC_HINT"
	InfoPruneRetryComponentHint = "INFO_PRUNE_RETRY_COMPONENT_HINT"
	InfoPruneRetryHint          = "INFO_PRUNE_RETRY_HINT"
	InfoPruneReviewAuditHint    = "INFO_PRUNE_REVIEW_AUDIT_HINT"
	InfoPruneSlowDeletesHint    = "INFO_PRUNE_SLOW_DELETES_HINT"

	InfoServiceScalingDeployHint = "INFO_SERVICE_SCALING_DEPLOY_HINT"
	InfoServiceConsoleLink       = "INFO_SERVICE_CONSOLE_LINK"
)

const (
	WarnSaveSecret         = "WARN_SAVE_SECRET"
	WarnAWSSSOLogin        = "WARN_AWS_SSO_LOGIN"
	WarnConcurrencyScaling = "WARN_CONCURRENCY_SCALING"

	WarnEndpointNoHostname = "WARN_ENDPOINT_NO_HOSTNAME"

	WarnImageInstanceWeightCapacity              = "WARN_IMAGE_INSTANCE_WEIGHT_CAPACITY"
	WarnImageInstanceWeightCapacityNoExample     = "WARN_IMAGE_INSTANCE_WEIGHT_CAPACITY_NO_EXAMPLE"
	WarnImageInstanceRepositoryCapacity          = "WARN_IMAGE_INSTANCE_REPOSITORY_CAPACITY"
	WarnImageInstanceRepositoryCapacityNoExample = "WARN_IMAGE_INSTANCE_REPOSITORY_CAPACITY_NO_EXAMPLE"
	WarnInferencePipelineMetadataUnverified      = "WARN_INFERENCE_PIPELINE_METADATA_UNVERIFIED"
	WarnModelPipelineOutsideScope                = "WARN_MODEL_PIPELINE_OUTSIDE_SCOPE"
	WarnInferenceRuntimeVersionUnverified        = "WARN_INFERENCE_RUNTIME_VERSION_UNVERIFIED"

	WarnServiceInstanceOversizeNoExample           = "WARN_SERVICE_INSTANCE_OVERSIZE_NO_EXAMPLE"
	WarnServiceInstanceRepositoryOversizeNoExample = "WARN_SERVICE_INSTANCE_REPOSITORY_OVERSIZE_NO_EXAMPLE"

	WarnNetworkEdgeActivate    = "WARN_NETWORK_EDGE_ACTIVATE"
	WarnNetworkEdgeDelete      = "WARN_NETWORK_EDGE_DELETE"
	WarnNetworkEdgeDNS         = "WARN_NETWORK_EDGE_DNS"
	WarnNetworkZoneCountExpand = "WARN_NETWORK_ZONE_COUNT_EXPAND"
)

const (
	ErrIDRequired                      = "ERR_ID_REQUIRED"
	ErrCodeFileNotFound                = "ERR_FILE_NOT_FOUND"
	ErrCodeFileRead                    = "ERR_FILE_READ"
	ErrCodeFileWrite                   = "ERR_FILE_WRITE"
	ErrCodeInvalidProject              = "ERR_INVALID_PROJECT"
	ErrorProjectNotFound               = "ERR_PROJECT_NOT_FOUND"
	ErrorNetworkImmutableCIDR          = "ERR_NETWORK_IMMUTABLE_CIDR"
	ErrorNetworkImmutableDeployed      = "ERR_NETWORK_IMMUTABLE_DEPLOYED"
	ErrorNetworkZoneCountDecrease      = "ERR_NETWORK_ZONE_COUNT_DECREASE"
	ErrorNetworkZoneCountNotIncreased  = "ERR_NETWORK_ZONE_COUNT_NOT_INCREASED"
	ErrorNetworkEdgeDeleteBlocked      = "ERR_NETWORK_EDGE_DELETE_BLOCKED"
	ErrorNetworkDeleteBlocked          = "ERR_NETWORK_DELETE_BLOCKED"
	ErrorBootstrapRootCredentials      = "ERR_BOOTSTRAP_ROOT_CREDENTIALS"
	ErrorBootstrapAccountMismatch      = "ERR_BOOTSTRAP_ACCOUNT_MISMATCH"
	ErrorBootstrapPrivileges           = "ERR_BOOTSTRAP_PRIVILEGES"
	ErrorBootstrapAutomationRoleAssume = "ERR_BOOTSTRAP_AUTOMATION_ROLE_ASSUME"
	ErrorInferenceActionUnknown        = "ERR_INFERENCE_ACTION_UNKNOWN"
	ErrorInferenceImageInstance        = "ERR_INFERENCE_IMAGE_INSTANCE"
	ErrorInferencePipelineMetadata     = "ERR_INFERENCE_PIPELINE_METADATA"
	ErrorInferencePipelineOutsideScope = "ERR_INFERENCE_PIPELINE_OUTSIDE_SCOPE"
	ErrorInferenceRuntimeOutsideScope  = "ERR_INFERENCE_RUNTIME_OUTSIDE_SCOPE"
	ErrorInferenceServiceInstance      = "ERR_INFERENCE_SERVICE_INSTANCE"
)

// initializeMessages populates the registry with all application messages.
// Messages are organized into separate files by category.
func initializeMessages() map[string]Message {
	messages := make(map[string]Message)

	maps.Copy(messages, registerSuccessMessages())
	maps.Copy(messages, registerErrorMessages())
	maps.Copy(messages, registerInfoMessages())
	maps.Copy(messages, registerWarningMessages())

	return messages
}
