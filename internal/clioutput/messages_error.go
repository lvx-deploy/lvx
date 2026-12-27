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

import "lvx-deploy/internal/defaults"

func registerErrorMessages() map[string]Message {
	messages := make(map[string]Message)

	messages[ErrIDRequired] = ErrorMessage(
		ErrIDRequired,
		"ID Required",
		"ID is required",
	)

	messages[ErrorProjectNotFound] = ErrorMessage(
		ErrorProjectNotFound,
		"Project Not Found",
		DetailLines(
			"No project found",
			"Run `lvx project init` to create a new project",
		),
	)

	messages[ErrorNetworkImmutableDeployed] = ErrorMessage(
		ErrorNetworkImmutableDeployed,
		"Network Immutable",
		DetailLines(
			"Network foundation CIDR cannot be changed after deploy",
			"Zone count may be increased with `lvx network foundation edit --zone-count N` (decrease not allowed)",
		),
	)
	messages[ErrorNetworkImmutableCIDR] = ErrorMessage(
		ErrorNetworkImmutableCIDR,
		"Network CIDR Immutable",
		DetailLines(
			"VPC CIDR cannot be changed after the network foundation is deployed",
			"Delete the network foundation and add a new one to use a different CIDR (`lvx network foundation delete`, then `lvx network foundation add`)",
		),
	)
	messages[ErrorNetworkZoneCountDecrease] = ErrorMessage(
		ErrorNetworkZoneCountDecrease,
		"Zone Count Cannot Decrease",
		DetailLines(
			"Availability zone count can only be increased after the network is deployed",
			"Removing AZs would orphan subnets and edge resources",
		),
	)
	messages[ErrorNetworkZoneCountNotIncreased] = ErrorMessage(
		ErrorNetworkZoneCountNotIncreased,
		"Zone Count Unchanged",
		DetailLines(
			"The requested zone count must be greater than the number of AZs already deployed",
			"Check `az_count` in lvx-state.yaml or run `lvx plan` after raising zone_count in the plan",
		),
	)
	messages[ErrorNetworkEdgeDeleteBlocked] = ErrorMessage(
		ErrorNetworkEdgeDeleteBlocked,
		"Active Services",
		DetailLines(
			"Cannot delete network edge while %d active service(s) exist",
			"Delete or stop services first",
		),
	)
	messages[ErrorNetworkDeleteBlocked] = ErrorMessage(
		ErrorNetworkDeleteBlocked,
		"Deployed Services",
		DetailLines(
			"Cannot delete the network while %d deployed service(s) exist",
			"Delete services first",
		),
	)

	messages[ErrorBootstrapRootCredentials] = ErrorMessage(
		ErrorBootstrapRootCredentials,
		"Root Credentials Not Allowed",
		DetailLines(
			"AWS root user credentials cannot be used with "+defaults.ProductDisplayName,
			"Create an IAM user or role and configure its credentials instead",
		),
	)
	messages[ErrorBootstrapAccountMismatch] = ErrorMessage(
		ErrorBootstrapAccountMismatch,
		"Account Mismatch",
		DetailLines(
			"%s",
			"Use credentials for the bootstrapped account or initialize a new project",
		),
	)
	messages[ErrorBootstrapPrivileges] = ErrorMessage(
		ErrorBootstrapPrivileges,
		"Cloud Bootstrap Privileges Required",
		DetailLines(
			"%s",
			"Cloud bootstrap needs CloudFormation and IAM permissions to create "+defaults.ProductDisplayName+" IAM roles",
		),
	)
	messages[ErrorBootstrapAutomationRoleAssume] = ErrorMessage(
		ErrorBootstrapAutomationRoleAssume,
		"Automation Role Assumption Failed",
		DetailLines(
			"%s",
			"If this project uses team access control, your AWS SSO permission set must match the project's operator role",
		),
	)

	messages[ErrorInferenceRuntimeOutsideScope] = ErrorMessage(
		ErrorInferenceRuntimeOutsideScope,
		"Unsupported Runtime",
		DetailLines(
			"%s uses runtime %s, which LVX Deploy cannot deploy",
			"Choose vLLM to serve a compatible Hugging Face text-generation model",
		),
	)
	messages[ErrorInferencePipelineOutsideScope] = ErrorMessage(
		ErrorInferencePipelineOutsideScope,
		"Unsupported Model Pipeline",
		DetailLines(
			"%s resolves to Hugging Face pipeline %s; inference images require text-generation.",
			"Choose a model whose pipeline_tag is text-generation; changing the runtime cannot enable this pipeline",
		),
	)
	messages[ErrorInferencePipelineMetadata] = ErrorMessage(
		ErrorInferencePipelineMetadata,
		"Explicit Runtime Required",
		DetailLines(
			"%s has no Hugging Face pipeline metadata, so LVX Deploy cannot confirm that it is a text-generation model",
			"Confirm that this is a text-generation model compatible with vLLM, then explicitly select --runtime vllm to continue",
		),
	)
	messages[ErrorInferenceImageInstance] = ErrorMessage(
		ErrorInferenceImageInstance,
		"Unsupported Image Build Instance",
		DetailLines(
			"%s uses incompatible image-build instance: %s",
			"Choose an x86_64 instance with exactly one NVIDIA GPU for the image build worker",
		),
	)
	messages[ErrorInferenceServiceInstance] = ErrorMessage(
		ErrorInferenceServiceInstance,
		"Unsupported Service Instance",
		DetailLines(
			"%s uses incompatible service instance: %s",
			"Choose an x86_64 instance with exactly one NVIDIA GPU and an architecture matching the image",
		),
	)
	messages[ErrorInferenceActionUnknown] = ErrorMessage(
		ErrorInferenceActionUnknown,
		"Unknown Inference Action",
		"LVX Deploy cannot evaluate the requested inference action for %s",
	)

	return messages
}
