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

func registerSuccessMessages() map[string]Message {
	messages := make(map[string]Message)

	messages[SuccessProjectCreated] = SuccessMessage(
		SuccessProjectCreated,
		"Project Created",
		"%s created",
	)
	messages[SuccessProjectEdited] = SuccessMessage(
		SuccessProjectEdited,
		"Project Edited",
		"Project %s (%s) edited in "+planFileName,
	)
	messages[SuccessBootstrapBound] = SuccessMessage(
		SuccessBootstrapBound,
		"Cloud Bootstrap Complete",
		DetailLines(
			"Project bootstrapped to AWS account %s",
			"Region %s recorded in lvx-state.yaml",
		),
	)
	messages[SuccessBootstrapAlreadyBound] = SuccessMessage(
		SuccessBootstrapAlreadyBound,
		"Cloud Bootstrap Complete",
		"Project is already bootstrapped to AWS account %s",
	)
	messages[OKProjectDeleted] = SuccessMessage(
		OKProjectDeleted,
		"Project Planned for Deletion",
		"Project %s (%s) planned for deletion in "+planFileName,
	)
	messages[OKProjectRestored] = SuccessMessage(
		OKProjectRestored,
		"Project Restored",
		"Project %s (%s) restored in "+planFileName,
	)
	messages[OKModelAdded] = SuccessMessage(
		OKModelAdded,
		"Model Added",
		"New model added to "+planFileName+":",
	)
	messages[OKModelEdited] = SuccessMessage(
		OKModelEdited,
		"Model Edited",
		"Model %s edited in "+planFileName+":",
	)
	messages[OKModelDeleted] = SuccessMessage(
		OKModelDeleted,
		"Model Planned for Deletion",
		"Model %s planned for deletion in "+planFileName,
	)
	messages[OKModelRemoved] = SuccessMessage(
		OKModelRemoved,
		"Model Removed",
		"Model %s deleted from "+planFileName,
	)
	messages[OKModelRestored] = SuccessMessage(
		OKModelRestored,
		"Model Restored",
		"Model %s restored in "+planFileName,
	)

	messages[OKRuntimeAdded] = SuccessMessage(
		OKRuntimeAdded,
		"Runtime Added",
		"New runtime added to "+planFileName+":",
	)
	messages[OKRuntimeEdited] = SuccessMessage(
		OKRuntimeEdited,
		"Runtime Edited",
		"Runtime %s edited in "+planFileName+":",
	)
	messages[OKRuntimeDeleted] = SuccessMessage(
		OKRuntimeDeleted,
		"Runtime Planned for Deletion",
		"Runtime %s planned for deletion in "+planFileName,
	)
	messages[OKRuntimeRemoved] = SuccessMessage(
		OKRuntimeRemoved,
		"Runtime Removed",
		"Runtime %s deleted from "+planFileName,
	)
	messages[OKRuntimeRestored] = SuccessMessage(
		OKRuntimeRestored,
		"Runtime Restored",
		"Runtime %s restored in "+planFileName,
	)

	messages[OKImageAdded] = SuccessMessage(
		OKImageAdded,
		"Image Added",
		"New image added to "+planFileName+":",
	)
	messages[OKImageEdited] = SuccessMessage(
		OKImageEdited,
		"Image Edited",
		"Image %s edited in "+planFileName+":",
	)
	messages[OKImageDeleted] = SuccessMessage(
		OKImageDeleted,
		"Image Planned for Deletion",
		"Image %s planned for deletion in "+planFileName,
	)
	messages[OKImageRemoved] = SuccessMessage(
		OKImageRemoved,
		"Image Removed",
		"Image %s deleted from "+planFileName,
	)
	messages[OKImageRestored] = SuccessMessage(
		OKImageRestored,
		"Image Restored",
		"Image %s restored in "+planFileName,
	)

	messages[OKServiceAdded] = SuccessMessage(
		OKServiceAdded,
		"Service Added",
		"New service added to "+planFileName+":",
	)
	messages[OKServiceEdited] = SuccessMessage(
		OKServiceEdited,
		"Service Edited",
		"Service %s edited in "+planFileName+":",
	)
	messages[OKServiceDeleted] = SuccessMessage(
		OKServiceDeleted,
		"Service Planned for Deletion",
		"Service %s planned for deletion in "+planFileName,
	)
	messages[OKServiceRemoved] = SuccessMessage(
		OKServiceRemoved,
		"Service Removed",
		"Service %s deleted from "+planFileName,
	)
	messages[OKServiceRestored] = SuccessMessage(
		OKServiceRestored,
		"Service Restored",
		"Service %s restored in "+planFileName,
	)

	messages[OKEndpointAdded] = SuccessMessage(
		OKEndpointAdded,
		"Endpoint Added",
		"New endpoint added to "+planFileName+":",
	)
	messages[OKEndpointEdited] = SuccessMessage(
		OKEndpointEdited,
		"Endpoint Edited",
		"Endpoint %s edited in "+planFileName+":",
	)
	messages[OKEndpointDeleted] = SuccessMessage(
		OKEndpointDeleted,
		"Endpoint Planned for Deletion",
		"Endpoint %s planned for deletion in "+planFileName,
	)
	messages[OKEndpointRemoved] = SuccessMessage(
		OKEndpointRemoved,
		"Endpoint Removed",
		"Endpoint %s deleted from "+planFileName,
	)
	messages[OKEndpointRestored] = SuccessMessage(
		OKEndpointRestored,
		"Endpoint Restored",
		"Endpoint %s restored in "+planFileName,
	)

	messages[OKKeyAdded] = SuccessMessage(
		OKKeyAdded,
		"Key Added",
		"New key added to "+planFileName+":",
	)
	messages[OKKeyEdited] = SuccessMessage(
		OKKeyEdited,
		"Key Edited",
		"Key %s edited in "+planFileName+":",
	)
	messages[OKKeyDeleted] = SuccessMessage(
		OKKeyDeleted,
		"Key Planned for Deletion",
		"Key %s planned for deletion in "+planFileName,
	)
	messages[OKKeyRemoved] = SuccessMessage(
		OKKeyRemoved,
		"Key Removed",
		"Key %s deleted from "+planFileName,
	)
	messages[OKKeyRestored] = SuccessMessage(
		OKKeyRestored,
		"Key Restored",
		"Key %s restored in "+planFileName,
	)
	messages[OKKeyRotated] = SuccessMessage(
		OKKeyRotated,
		"Key Planned for Rotation",
		"Key %s planned for rotation in "+planFileName,
	)

	messages[OKCredentialDockerHubAdded] = SuccessMessage(
		OKCredentialDockerHubAdded,
		"Docker Hub Credential Added",
		"Docker Hub username %s added to "+planFileName,
	)
	messages[OKCredentialDockerHubEdited] = SuccessMessage(
		OKCredentialDockerHubEdited,
		"Docker Hub Credential Edited",
		"Docker Hub username edited in "+planFileName,
	)
	messages[OKCredentialDockerHubRefreshed] = SuccessMessage(
		OKCredentialDockerHubRefreshed,
		"Docker Hub Token Refresh Planned",
		"Docker Hub token refresh planned in "+planFileName,
	)
	messages[OKCredentialDockerHubDeleted] = SuccessMessage(
		OKCredentialDockerHubDeleted,
		"Docker Hub Credential Removed",
		"Docker Hub credentials removed from "+planFileName,
	)
	messages[OKCredentialDockerHubRestored] = SuccessMessage(
		OKCredentialDockerHubRestored,
		"Docker Hub Credential Restored",
		"Docker Hub credentials restored in "+planFileName,
	)
	messages[OKCredentialHuggingFaceAdded] = SuccessMessage(
		OKCredentialHuggingFaceAdded,
		"Hugging Face Credential Added",
		"Hugging Face authentication enabled in "+planFileName,
	)
	messages[OKCredentialHuggingFaceRefreshed] = SuccessMessage(
		OKCredentialHuggingFaceRefreshed,
		"Hugging Face Token Refresh Planned",
		"Hugging Face token refresh planned in "+planFileName,
	)
	messages[OKCredentialHuggingFaceDeleted] = SuccessMessage(
		OKCredentialHuggingFaceDeleted,
		"Hugging Face Credential Removed",
		"Hugging Face authentication removed from "+planFileName,
	)
	messages[OKCredentialHuggingFaceRestored] = SuccessMessage(
		OKCredentialHuggingFaceRestored,
		"Hugging Face Credential Restored",
		"Hugging Face authentication restored in "+planFileName,
	)

	messages[OKNetworkAdded] = SuccessMessage(
		OKNetworkAdded,
		"Network Added",
		"Network foundation added to "+planFileName+" (CIDR %s, %d zones)",
	)
	messages[OKNetworkEdited] = SuccessMessage(
		OKNetworkEdited,
		"Network Edited",
		"Network configuration updated in "+planFileName,
	)
	messages[OKNetworkDeleted] = SuccessMessage(
		OKNetworkDeleted,
		"Network Planned for Deletion",
		"Network planned for deletion in "+planFileName,
	)
	messages[OKNetworkRemoved] = SuccessMessage(
		OKNetworkRemoved,
		"Network Removed",
		"Network removed from "+planFileName,
	)
	messages[OKNetworkRestored] = SuccessMessage(
		OKNetworkRestored,
		"Network Restored",
		"Network restored in "+planFileName,
	)

	return messages
}
