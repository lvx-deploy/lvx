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

package flags

import (
	"lvx-deploy/internal/types/plan"
)

// Common flags (used across multiple commands)
const (
	Name      = "name"
	NameShort = "n"
	NameDesc  = "A human friendly name"

	Desc      = "desc"
	DescShort = "d"
	DescDesc  = "An optional, short description"

	ComponentID     = "component-id"
	ComponentIDDesc = "ID of the component to target"

	Verbose      = "verbose"
	VerboseShort = "v"
	VerboseDesc  = "Show step-by-step plan detail and extra staging progress"

	ResolveVerboseDesc = "Show resolve summaries and HTTP request lines (Hugging Face and runtime)"
	ResolveDebugDesc   = "Print raw HTTP response bodies during resolve"
	Debug              = "debug"
	DebugShort         = "D"

	Yes      = "yes"
	YesShort = "y"
	YesDesc  = "Skip all confirmations and proceed with the operation"

	KeepLocal      = "keep-local-files"
	KeepLocalShort = "K"
	KeepLocalDesc  = "Keep lvx-plan.yaml and lvx-state.yaml after a successful project shell delete (default: remove them)"

	Cascade      = "cascade"
	CascadeShort = "C"
	CascadeDesc  = "Also plan dependent components for deletion (runtime stack only: keys, endpoints, services)"

	DryRun     = "dry-run"
	DryRunDesc = "Simulate deployment without making changes"
)

// AWS-specific flags
const (
	AWSProfile     = "aws-profile"
	AWSProfileDesc = "AWS profile for this project (optional; overridden by .lvx-deploy/local.yaml, else AWS_PROFILE)"

	AWSOperatorRole     = "operator-role"
	AWSOperatorRoleDesc = "IAM role or user ARN that may assume the LVX Deploy role (shared team operator; optional at init)"

	Region     = "region"
	RegionDesc = "Cloud region for this project (e.g. us-east-1)"

	Username     = "username"
	UsernameDesc = "Docker Hub username used for ECR pull-through cache credentials"

	NetworkCIDR                  = "cidr"
	NetworkCIDRDesc              = "VPC CIDR block for the network (e.g. " + plan.DefaultNetworkCIDR + ")"
	NetworkZoneCount             = "zone-count"
	NetworkZoneCountDesc         = "Number of availability zones for the network (1-6)"
	NetworkEdgeEnabled           = "edge-enabled"
	NetworkEdgeEnabledDesc       = "Whether network edge (load balancer) is enabled: true provisions ALB; false removes ALB to stop billing while keeping the VPC"
	NetworkEdgeEgressNATMode     = "nat-mode"
	NetworkEdgeEgressNATModeDesc = "NAT Gateway topology for private-subnet egress: single (one NAT, ~$32/mo idle) or per_az (one NAT per AZ for AZ-resilient egress)"

	NetworkEdgeWAFRateLimit      = "rate-limit"
	NetworkEdgeWAFRateLimitDesc  = "WAF rate-based rule: max requests per 5 minutes per IP on the project ALB"
	NetworkEdgeWAFChatBodyPolicy = "chat-body-size-policy"
)

const (
	ModelRef      = "ref"
	ModelRefShort = "r"
	ModelRefDesc  = "HuggingFace model ID to update the source to (org/model or org/model:<revision>)"
)

const (
	ImageInstanceType     = "instance-type"
	ImageInstanceTypeDesc = "EC2 instance type for the image build worker. v0.1 requires one NVIDIA GPU and x86_64; default g5.xlarge when offered, otherwise the closest eligible regional type. This is not the service fleet size."
)

const (
	ServiceModel      = "model"
	ServiceModelShort = "m"
	ServiceModelDesc  = "Existing model (mdl-id, name, or ref) or HuggingFace ref (org/model or org/model:<revision>)"

	ServiceImage     = "image"
	ServiceImageDesc = "Image ID, name, or unique prefix (img-xxxxxxxx)"

	ServiceInstanceType     = "instance-type"
	ServiceInstanceTypeDesc = "EC2 instance type for the service fleet. v0.1 requires one NVIDIA GPU and x86_64; default g5.xlarge when offered, otherwise the closest eligible regional type. Cannot change after deploy - add a service and cut over the endpoint."

	ServiceRuntime     = "runtime"
	ServiceRuntimeDesc = "vLLM runtime: recommended default: vllm@v0.34.0; use vllm@latest for latest stable, or vllm@<version> for a specific version. The selected container digest is pinned."

	ServiceMinInstances      = "min-instances"
	ServiceMinInstancesShort = "i"
	ServiceMinInstancesDesc  = "Minimum number of running instances. Autoscaling requires a positive minimum. Set both bounds to 0 to stop the fleet."

	ServiceMaxInstances      = "max-instances"
	ServiceMaxInstancesShort = "I"
	ServiceMaxInstancesDesc  = "Maximum number of running instances. Set above a positive minimum to enable autoscaling. Equal bounds keep capacity fixed."

	ServiceConcurrencyTarget     = "concurrency-target"
	ServiceConcurrencyTargetDesc = "Target average number of in-flight chat requests per healthy instance. Start with the default of 1.0 and tune for your workload."

	ServiceUsageLogging     = "usage-logging"
	ServiceUsageLoggingDesc = "Log one structured usage event per inference request (status, latency, token counts, API key ID) to a dedicated CloudWatch log group in your account. Enabled by default; use --usage-logging=false to disable. Prompts, responses, and credentials are never logged."

	ServiceUsageLogRetention     = "usage-log-retention"
	ServiceUsageLogRetentionDesc = "CloudWatch retention in days for usage logs; new services keep 7 days unless set. Must be a CloudWatch-supported value, e.g. 1, 3, 5, 7, 14, 30, 60, 90, 180, 365."
)

const (
	EndpointHostname     = "hostname"
	EndpointHostnameDesc = "Desired external hostname for the endpoint (e.g. api.example.com). If empty, callers may use TargetHostname directly for quick testing."

	EndpointPathPrefix     = "path-prefix"
	EndpointPathPrefixDesc = "URI prefix under which the service is exposed (e.g. /v1, /chat)"

	EndpointRequireAuth     = "require-auth"
	EndpointRequireAuthDesc = "Require API key authentication (set false to allow anonymous access)"

	EndpointPublicRateLimit     = "public-rate-limit"
	EndpointPublicRateLimitDesc = "Per-IP requests per minute for a public endpoint (lvx-auth; default sidecar cap when omitted)"

	EndpointWithKey      = "with-key"
	EndpointWithKeyShort = "k"
	EndpointWithKeyDesc  = "Also add an API key to the plan (auth-required endpoints only). Use --with-key to derive a name, or --with-key=NAME or --with-key NAME for a specific key name"

	EndpointService     = "service"
	EndpointServiceDesc = "Service ID, name, or unique prefix (srv-xxxxxxxx) to route this endpoint to"
)

// Key rate-limit flags (lvx key add/edit, lvx endpoint add --with-key).
// Long name is --rate-limit for convenience; plan YAML and auth JSON use rate_limit_per_min.
const (
	KeyRateLimitPerMin     = "rate-limit"
	KeyRateLimitPerMinDesc = "Maximum API requests per minute for this key"
)
