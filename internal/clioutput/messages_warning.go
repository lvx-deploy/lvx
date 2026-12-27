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

func registerWarningMessages() map[string]Message {
	messages := make(map[string]Message)

	messages[WarnSaveSecret] = WarningMessage(
		WarnSaveSecret,
		"Save Secret",
		"%s",
	)

	messages[WarnAWSSSOLogin] = WarningMessage(
		WarnAWSSSOLogin,
		"AWS SSO Login Required",
		"Run `aws sso login --profile %s` to login to AWS",
	)

	messages[WarnConcurrencyScaling] = WarningMessage(
		WarnConcurrencyScaling,
		"Tune autoscaling for your workload",
		DetailLines(
			"Load-test your scaling target with representative traffic.",
			"The default of 1.0 is a starting point. Tune --concurrency-target for your model, GPU and traffic.",
			"Scaling depends on one-minute metrics. GPU instances can take minutes to start.",
			defaults.DocsURL+"/03-guides/service-autoscaling/#choose-and-validate-a-target",
		),
	)

	messages[WarnInferencePipelineMetadataUnverified] = WarningMessage(
		WarnInferencePipelineMetadataUnverified,
		"Model Pipeline Metadata Unavailable",
		DetailLines(
			"%s has no Hugging Face pipeline metadata",
			"Confirm that it is a text-generation model compatible with vLLM",
		),
	)
	messages[WarnModelPipelineOutsideScope] = WarningMessage(
		WarnModelPipelineOutsideScope,
		"Unsupported Model Pipeline",
		"This model uses a non-text-generation pipeline and cannot be used to create an inference image. Choose a text-generation model.",
	)

	messages[WarnImageInstanceWeightCapacity] = WarningMessage(
		WarnImageInstanceWeightCapacity,
		"",
		DetailLines(
			"Estimated model weight size is %s, which exceeds the ~%s GiB of GPU memory available on %s.",
			"",
			"Consider an instance type with greater GPU capacity, such as %s.",
			"Estimated weight size does not include runtime memory overhead.",
		),
	)
	messages[WarnImageInstanceWeightCapacityNoExample] = WarningMessage(
		WarnImageInstanceWeightCapacityNoExample,
		"",
		DetailLines(
			"Estimated model weight size is %s, which exceeds the ~%s GiB of GPU memory available on %s.",
			"",
			"Consider an instance type with greater GPU capacity.",
			"Estimated weight size does not include runtime memory overhead.",
		),
	)
	messages[WarnImageInstanceRepositoryCapacity] = WarningMessage(
		WarnImageInstanceRepositoryCapacity,
		"",
		DetailLines(
			"Resolved model repository size is %s, which is larger than the ~%s GiB of GPU memory available on %s.",
			"",
			"Repository size does not directly determine runtime GPU memory usage. If you encounter memory errors, consider an instance type with greater GPU capacity, such as %s.",
		),
	)
	messages[WarnImageInstanceRepositoryCapacityNoExample] = WarningMessage(
		WarnImageInstanceRepositoryCapacityNoExample,
		"",
		DetailLines(
			"Resolved model repository size is %s, which is larger than the ~%s GiB of GPU memory available on %s.",
			"",
			"Repository size does not directly determine runtime GPU memory usage. If you encounter memory errors, consider an instance type with greater GPU capacity.",
		),
	)

	messages[WarnServiceInstanceOversizeNoExample] = WarningMessage(
		WarnServiceInstanceOversizeNoExample,
		"",
		DetailLines(
			"Estimated model weight size is %s, which exceeds the ~%s GiB of GPU memory available on %s (service fleet).",
			"",
			"Estimated weight size does not include runtime memory overhead.",
		),
	)
	messages[WarnServiceInstanceRepositoryOversizeNoExample] = WarningMessage(
		WarnServiceInstanceRepositoryOversizeNoExample,
		"",
		DetailLines(
			"Resolved model repository size is %s, which is larger than the ~%s GiB of GPU memory available on %s (service fleet).",
			"",
			"Repository size does not directly determine runtime GPU memory usage.",
		),
	)

	messages[InfoCredentialEnvHint] = WarningMessage(
		InfoCredentialEnvHint,
		"Before Deploy",
		DetailLines(
			"%s environment variable not set",
			"",
			"Run the following command to set the environment variable before next deployment so the credential can be stored in AWS Secrets Manager (secrets are never stored in the plan or state files):",
			"",
			"  export %s=%s",
		),
	)

	messages[WarnNetworkEdgeActivate] = WarningMessage(
		WarnNetworkEdgeActivate,
		"Load Balancer DNS May Change",
		DetailLines(
			"Adding network edge recreates the load balancer.",
			"The public URL will change unless you use a custom domain.",
			"The next `lvx deploy` automatically rewires HTTP endpoints and custom-hostname HTTPS listener rules to the new edge; update client URLs for HTTP endpoints and confirm DNS for custom hostnames",
		),
	)
	messages[WarnNetworkZoneCountExpand] = WarningMessage(
		WarnNetworkZoneCountExpand,
		"Zone Count Increase Is Permanent",
		DetailLines(
			"Decreasing zone count after network foundation has been deployed is not supported",
			"To decrease zone count, delete and recreate the network foundation (`lvx network foundation delete`, then `lvx network foundation add`)",
			"The next `lvx deploy` will add subnets and related routing; extra network resources may increase costs",
			"More zones can help staging and build workers try other AZs; however, instance capacity is not guaranteed",
		),
	)
	messages[WarnNetworkEdgeDelete] = WarningMessage(
		WarnNetworkEdgeDelete,
		"Network Edge Will Be Removed",
		DetailLines(
			"The load balancer and related edge resources will be removed on the next `lvx deploy`.",
			"Load balancer charges stop; your VPC and subnets (network foundation) stay as they are.",
			"Any public API URL(s) will stop working until you run `lvx network edge add` and deploy.",
		),
	)
	messages[InfoNetworkDeleteDeployHint] = WarningMessage(
		InfoNetworkDeleteDeployHint,
		"",
		"The deployed network foundation (VPC, subnets, load balancer, and related resources) will be deleted on the next `lvx deploy`",
	)
	messages[InfoNetworkDeleteStagingWorkersHint] = WarningMessage(
		InfoNetworkDeleteStagingWorkersHint,
		"Staging Workers Will Be Stopped",
		"Active staging or build workers will be terminated when you run `lvx deploy` to delete the network",
	)
	messages[WarnNetworkEdgeDNS] = WarningMessage(
		WarnNetworkEdgeDNS,
		"Load Balancer DNS May Change",
		DetailLines(
			"This deploy recreates the network edge load balancer.",
			"The public URL will change unless you use a custom domain.",
		),
	)
	messages[InfoNetworkEdgeEgressNATModeChanged] = WarningMessage(
		InfoNetworkEdgeEgressNATModeChanged,
		"NAT Topology Will Change",
		DetailLines(
			"Changing NAT mode updates egress routing on the next deploy.",
			"Private-subnet egress may be briefly interrupted while NAT gateways and route tables are reconciled.",
		),
	)

	messages[WarnEndpointNoHostname] = WarningMessage(
		WarnEndpointNoHostname,
		"No Hostname Provided",
		DetailLines(
			"Endpoint %s",
			"No hostname was provided",
			"This endpoint will use the AWS load balancer URL over HTTP",
			"Add --%s <domain> to use a custom domain with HTTPS",
		),
	)
	messages[InfoEndpointCustomHostnameHint] = WarningMessage(
		InfoEndpointCustomHostnameHint,
		"Custom Hostname Configured",
		DetailLines(
			"Endpoint %s",
			"Custom hostname configured: %s",
			"DNS records required for HTTPS will be provided during deployment",
		),
	)
	messages[InfoEndpointHTTPOnlyNotice] = WarningMessage(
		InfoEndpointHTTPOnlyNotice,
		"HTTP Endpoint",
		DetailLines(
			"Endpoint %s",
			"This endpoint is using HTTP. Add a custom hostname to use HTTPS.",
		),
	)
	messages[InfoEndpointCustomHostnameUnsupported] = WarningMessage(
		InfoEndpointCustomHostnameUnsupported,
		"Custom Hostname Not Yet Supported",
		DetailLines(
			"Endpoint %s",
			"Custom hostnames are not supported yet",
			"Omit --hostname to deploy over HTTP on the AWS load balancer URL",
		),
	)
	messages[InfoEndpointDNSValidationRequired] = WarningMessage(
		InfoEndpointDNSValidationRequired,
		"Certificate DNS Validation Required",
		DetailLines(
			"Endpoint %s",
			"Create this DNS record so ACM can validate domain ownership:",
			"Type:  %s",
			"Name:  %s",
			"Value: %s",
			"Then run `lvx deploy` again",
		),
	)
	messages[InfoEndpointDNSValidationWaiting] = WarningMessage(
		InfoEndpointDNSValidationWaiting,
		"Still Waiting for Certificate Validation",
		DetailLines(
			"Endpoint %s",
			"ACM has not issued the certificate for %s yet",
			"Confirm the validation CNAME exists, then run `lvx deploy` again",
		),
	)
	messages[InfoEndpointDNSRequired] = WarningMessage(
		InfoEndpointDNSRequired,
		"Endpoint DNS Required",
		DetailLines(
			"Endpoint %s",
			"Point your hostname at the load balancer:",
			"Type:  %s",
			"Name:  %s",
			"Value: %s",
			"Replace any conflicting exact record for this hostname; the exact CNAME takes precedence over wildcards",
			"Then run `lvx deploy` again",
		),
	)
	messages[InfoEndpointDNSWaiting] = WarningMessage(
		InfoEndpointDNSWaiting,
		"Still Waiting for Endpoint DNS",
		DetailLines(
			"Endpoint %s",
			"%s does not yet resolve to the load balancer",
			"Confirm the CNAME and remove conflicting records (including wildcards), then run `lvx deploy` again",
		),
	)
	messages[InfoEndpointPublicHint] = WarningMessage(
		InfoEndpointPublicHint,
		"Public API (No Authentication)",
		DetailLines(
			"Endpoint %s will be reachable without an API key",
			"Anyone who can reach the URL can use your model; not recommended for production",
			"lvx-auth still applies a per-IP rate limit on public routes (override with --public-rate-limit on the endpoint)",
			"Set --%s=true and use --%s (or `lvx key add`) if you want authenticated access",
		),
	)

	return messages
}
