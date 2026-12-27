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

func registerInfoMessages() map[string]Message {
	messages := make(map[string]Message)

	messages[InfoProjectExists] = InfoMessage(
		InfoProjectExists,
		"Project Already Exists",
		"A project already exists in this folder: %s (%s)",
	)
	messages[InfoProjectInitCommitHint] = InfoHintMessage(
		InfoProjectInitCommitHint,
		"Version Control",
		"Commit "+planFileName+" to source control to track planned changes",
	)
	messages[InfoProjectAlreadyPlannedDelete] = InfoMessage(
		InfoProjectAlreadyPlannedDelete,
		"Already Planned for Deletion",
		"The project is already planned for deletion in "+planFileName,
	)
	messages[InfoProjectNotPlannedDelete] = InfoMessage(
		InfoProjectNotPlannedDelete,
		"Not Planned for Deletion",
		"The project is not planned for deletion",
	)
	messages[InfoProjectNoLongerPlannedDelete] = InfoMessage(
		InfoProjectNoLongerPlannedDelete,
		"Deletion Cancelled",
		"The project is no longer planned for deletion",
	)
	messages[InfoProjectDeleteDeployHint] = InfoMessage(
		InfoProjectDeleteDeployHint,
		"Project Shell Deletion",
		"Run `lvx deploy` to remove project-scoped resources (storage bucket, worker IAM, and security groups)",
	)
	messages[InfoPlanReviewHint] = InfoMessage(
		InfoPlanReviewHint,
		"Next Steps",
		"Run `lvx plan` to review your planned changes",
	)
	messages[InfoPlanDeployHint] = InfoMessage(
		InfoPlanDeployHint,
		"Next Steps",
		"Run `lvx deploy` to deploy those changes to your cloud",
	)
	messages[InfoKeyRotateImmediateSwap] = InfoHintMessage(
		InfoKeyRotateImmediateSwap,
		"Rotation Note",
		"On next deploy, lvx-auth will reload the allowlist (SSM signal when available, otherwise within ~30s via poll). The previous API key will stop working once the sidecar reloads.",
	)
	messages[InfoComponentNoLongerPlannedDelete] = InfoMessage(
		InfoComponentNoLongerPlannedDelete,
		"Deletion Cancelled",
		"The %s is no longer planned for deletion",
	)
	messages[InfoComponentNotPlannedDelete] = InfoMessage(
		InfoComponentNotPlannedDelete,
		"Not Planned for Deletion",
		"The %s is not planned for deletion",
	)
	messages[InfoImageDeployPipelineHint] = InfoMessage(
		InfoImageDeployPipelineHint,
		"Before Deploy",
		DetailLines(
			"Deploy will stage %s before this image can build%s",
			"Run `lvx plan` to review the full pipeline",
		),
	)
	// Preserve the existing message code while presenting version selection as information.
	messages[WarnInferenceRuntimeVersionUnverified] = InfoMessage(
		WarnInferenceRuntimeVersionUnverified,
		"Runtime Version Selected",
		DetailLines(
			"%s uses vLLM %s. The recommended default is %s",
			"This selection is outside our current tested baseline",
		),
	)
	messages[InfoInferenceUnsupportedCleanupOnly] = InfoHintMessage(
		InfoInferenceUnsupportedCleanupOnly,
		"Unsupported Configuration - Cleanup Only",
		DetailLines(
			"%s uses a configuration that LVX Deploy cannot deploy; it is retained for inspection and cleanup",
			"Rebuild, retry, and service rollout work for this component remains blocked",
		),
	)
	messages[InfoImageConsoleLink] = InfoMessage(
		InfoImageConsoleLink,
		"",
		"Image in AWS: %s",
	)
	messages[InfoImageBuildLogs] = InfoMessage(
		InfoImageBuildLogs,
		"",
		"Build logs in AWS CloudWatch: %s",
	)
	messages[InfoImageBuildHint] = InfoMessage(
		InfoImageBuildHint,
		"Before Deploy",
		DetailLines(
			"Deploy will build this image (model acquisition, runtime pull, and bake)%s",
			"Run `lvx plan` to review the full pipeline",
		),
	)
	messages[InfoDryRun] = InfoMessage(
		InfoDryRun,
		"Dry Run",
		DetailLines(
			"DRY RUN: No changes were made",
		),
	)
	messages[InfoDryRunPlanLocalOnly] = InfoHintMessage(
		InfoDryRunPlanLocalOnly,
		"Dry Run Preview",
		DetailLines(
			"This preview uses lvx-plan.yaml and lvx-state.yaml only (no live AWS deploy audit).",
			"A real deploy may add steps after cloud checks - for example network foundation repair. Authenticate with AWS to see the full plan.",
			"Run `lvx preflight` before `lvx deploy` when you are ready to apply changes.",
		),
	)
	messages[InfoNetworkZoneCountEdgeDeployHint] = InfoMessage(
		InfoNetworkZoneCountEdgeDeployHint,
		"Next Steps",
		"Network edge is enabled - the next `lvx deploy` also updates edge subnets and routing for the new zones",
	)
	messages[InfoNetworkEdgeEgressNATSingleCrossAZ] = InfoMessage(
		InfoNetworkEdgeEgressNATSingleCrossAZ,
		"Cross-AZ NAT Egress",
		"With nat mode single and multiple availability zones, private subnets in other AZs route egress through the NAT Gateway in the first AZ.",
	)
	messages[InfoNetworkEdgeEgressNATModeDisabledHint] = InfoMessage(
		InfoNetworkEdgeEgressNATModeDisabledHint,
		"NAT Mode Saved",
		"NAT mode is saved in the plan and will apply when you add edge and deploy",
	)
	messages[InfoNetworkAlreadyConfigured] = InfoMessage(
		InfoNetworkAlreadyConfigured,
		"Network Already Configured",
		DetailLines(
			"Network is already configured",
			"Use `lvx network foundation edit` to update it",
		),
	)
	messages[InfoNetworkNotConfigured] = InfoMessage(
		InfoNetworkNotConfigured,
		"Network Not Configured",
		DetailLines(
			"Network is not configured",
			"Use `lvx network foundation add` first",
		),
	)
	messages[InfoNetworkNotConfiguredInPlan] = InfoMessage(
		InfoNetworkNotConfiguredInPlan,
		"Network Not Configured",
		"Network is not configured in the plan",
	)
	messages[InfoNetworkAlreadyPlannedDelete] = InfoMessage(
		InfoNetworkAlreadyPlannedDelete,
		"Already Planned for Deletion",
		DetailLines(
			"Network is already planned for deletion",
			"Run `lvx deploy` to remove it",
		),
	)
	messages[InfoNetworkEdgeAlreadyRemoved] = InfoMessage(
		InfoNetworkEdgeAlreadyRemoved,
		"Edge Already Removed",
		DetailLines(
			"Network edge already removed",
			"Run `lvx deploy` to apply if not yet applied",
		),
	)
	messages[InfoNetworkEdgeAlreadyAdded] = InfoMessage(
		InfoNetworkEdgeAlreadyAdded,
		"Edge Already Added",
		"Network edge already added",
	)
	messages[InfoNetworkEdgeNATModeAlready] = InfoMessage(
		InfoNetworkEdgeNATModeAlready,
		"NAT Mode Unchanged",
		"Network edge NAT mode is already %s",
	)
	messages[InfoGeneric] = InfoMessage(
		InfoGeneric,
		"Notice",
		"%s",
	)
	messages[InfoCascadePlannedSummary] = InfoMessage(
		InfoCascadePlannedSummary,
		"Cascade Delete",
		"%s",
	)
	messages[InfoCredentialDockerHubAlreadyConfigured] = InfoMessage(
		InfoCredentialDockerHubAlreadyConfigured,
		"Already Configured",
		DetailLines(
			"Docker Hub credentials are already configured",
			"Use `lvx credentials edit dockerhub` to update the username",
			"Use `lvx credentials refresh docker_hub` to store a new token",
		),
	)
	messages[InfoCredentialHuggingFaceAlreadyConfigured] = InfoMessage(
		InfoCredentialHuggingFaceAlreadyConfigured,
		"Already Configured",
		DetailLines(
			"Hugging Face credentials are already configured",
			"Use `lvx credentials refresh huggingface` to store a new token",
			"Use `lvx credentials delete huggingface` to remove them first",
		),
	)
	messages[InfoCredentialDockerHubNotConfigured] = InfoMessage(
		InfoCredentialDockerHubNotConfigured,
		"Not Configured",
		"Docker Hub credentials are not configured in the plan",
	)
	messages[InfoCredentialHuggingFaceNotConfigured] = InfoMessage(
		InfoCredentialHuggingFaceNotConfigured,
		"Not Configured",
		"Hugging Face credentials are not configured in the plan",
	)
	messages[InfoCredentialDockerHubAlreadyPlannedDelete] = InfoMessage(
		InfoCredentialDockerHubAlreadyPlannedDelete,
		"Already Planned For Deletion",
		DetailLines(
			"Docker Hub credentials are already planned for deletion",
			"Run `lvx deploy` to remove the secret",
		),
	)
	messages[InfoCredentialHuggingFaceAlreadyPlannedDelete] = InfoMessage(
		InfoCredentialHuggingFaceAlreadyPlannedDelete,
		"Already Planned for Deletion",
		DetailLines(
			"Hugging Face credentials are already planned for deletion",
			"Run `lvx deploy` to remove the secret",
		),
	)
	messages[InfoCredentialDockerHubAddFirst] = InfoMessage(
		InfoCredentialDockerHubAddFirst,
		"Not Configured",
		DetailLines(
			"Docker Hub credentials are not configured",
			"Use `lvx credentials add dockerhub --%s <username>` first",
		),
	)
	messages[InfoCredentialDockerHubPlannedDelete] = InfoMessage(
		InfoCredentialDockerHubPlannedDelete,
		"Planned For Deletion",
		DetailLines(
			"Docker Hub credentials are planned for deletion",
			"Run `lvx deploy` to remove them, or `lvx credentials add dockerhub` to configure them again",
		),
	)
	messages[InfoCredentialRefreshAlreadyPlanned] = InfoMessage(
		InfoCredentialRefreshAlreadyPlanned,
		"Already Planned",
		DetailLines(
			"%s token refresh is already planned",
			"Run `lvx deploy` to store the current %s value in AWS Secrets Manager",
		),
	)
	messages[InfoCredentialRefreshPendingCreate] = InfoMessage(
		InfoCredentialRefreshPendingCreate,
		"Not Deployed Yet",
		DetailLines(
			"%s credentials are not in AWS yet",
			"The next `lvx deploy` stores the token from %s",
		),
	)
	messages[InfoAuditPruneAllHint] = InfoMessage(
		InfoAuditPruneAllHint,
		"Next Steps",
		"Run `lvx project prune` to delete all orphaned resources in %s (Warning: do not use if you have multiple LVX Deploy projects in the same region)",
	)
	messages[InfoAuditPruneComponentHint] = InfoMessage(
		InfoAuditPruneComponentHint,
		"Next Steps",
		"Run `lvx project prune --component-id <component-id>` to delete orphaned resources for that specific component",
	)
	messages[InfoAuditStaleJournalDeployHint] = InfoMessage(
		InfoAuditStaleJournalDeployHint,
		"Next Steps",
		"Run `lvx deploy` to reconcile journal state with AWS (no changes are applied by audit)",
	)
	messages[InfoPruneReviewAuditHint] = InfoMessage(
		InfoPruneReviewAuditHint,
		"Next Steps",
		"Run `lvx project audit` to review remaining orphaned resources",
	)
	messages[InfoPrunePendingAsyncHint] = InfoMessage(
		InfoPrunePendingAsyncHint,
		"Next Steps",
		"Some deletions are still in progress in AWS; run `lvx project audit` again in a few minutes to confirm cleanup",
	)
	messages[InfoPruneSlowDeletesHint] = InfoMessage(
		InfoPruneSlowDeletesHint,
		"Deletion Timing",
		"Some resources (NAT gateways, load balancers, security groups) can take a few minutes to finish deleting in AWS",
	)
	messages[InfoPruneRetryHint] = InfoMessage(
		InfoPruneRetryHint,
		"Next Steps",
		"Run `lvx project prune` to retry this prune",
	)
	messages[InfoPruneRetryComponentHint] = InfoMessage(
		InfoPruneRetryComponentHint,
		"Next Steps",
		"Run `lvx project prune --component-id %s` to retry this prune",
	)
	messages[InfoPlanApplyDeployHint] = InfoMessage(
		InfoPlanApplyDeployHint,
		"Next Steps",
		"Run `lvx deploy` to apply these changes",
	)
	messages[InfoPlanDiffPartialCoverage] = InfoHintMessage(
		InfoPlanDiffPartialCoverage,
		"Plan Diff Summary",
		"Order of Operations lists %d pending steps; Plan Diff Summary shows YAML for %d of them (steps without plan-shaped config, such as project storage, appear in the list only)",
	)
	messages[InfoPlanDiffModelStagingGrouped] = InfoHintMessage(
		InfoPlanDiffModelStagingGrouped,
		"Plan Diff Summary",
		"Plan Diff Summary lists %d models separately; Order of Operations runs them as one staging job",
	)
	messages[InfoEndpointPendingActionsFooter] = InfoMessage(
		InfoEndpointPendingActionsFooter,
		"Pending Actions",
		"Deployment complete with pending actions",
	)
	messages[InfoEndpointAuthRequiredHint] = InfoMessage(
		InfoEndpointAuthRequiredHint,
		"API Key Authentication Required",
		DetailLines(
			"Endpoint %s requires API key authentication by default",
			"Create a key with `lvx key add %s`, then run `lvx deploy`",
		),
	)
	messages[InfoEndpointServiceRetargetHint] = InfoMessage(
		InfoEndpointServiceRetargetHint,
		"Service cutover",
		DetailLines(
			"Endpoint %s will route to the new service after `lvx deploy`",
			"Deploy the target service until it is ACTIVE and healthy, then deploy again to move traffic",
			"Verify the public URL, then scale down or delete the previous service when done",
		),
	)
	messages[InfoServiceConsoleLink] = InfoMessage(
		InfoServiceConsoleLink,
		"",
		"Service in AWS: %s",
	)
	messages[InfoServiceScalingDeployHint] = InfoHintMessage(
		InfoServiceScalingDeployHint,
		"Scaling",
		"%s",
	)
	return messages
}
