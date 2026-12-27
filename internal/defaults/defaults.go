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

package defaults

import (
	"fmt"
	"strings"
	"time"
)

const (
	WebsiteURL = "https://lvxdeploy.com"
	DocsURL    = WebsiteURL + "/docs"
	GitHubURL  = "https://github.com/lvx-deploy/lvx"

	ProductSlug        = "lvx-deploy"
	ProductDisplayName = "LVX Deploy"
	AWSNamePrefix      = "lvx"

	PlanFileName  = "lvx-plan.yaml"
	StateFileName = "lvx-state.yaml"

	LocalConfigDir      = ".lvx-deploy"
	LocalConfigRelPath  = LocalConfigDir + "/local.yaml"
	MutationLockRelPath = LocalConfigDir + "/mutation.lock"

	DockerHubUpstreamRegistryURL = "registry-1.docker.io"

	ProjectSecretsNamespace             = ProductSlug
	ProjectSecretDockerHubSuffix        = "docker-hub"
	ProjectSecretHuggingFaceSuffix      = "hugging-face"
	ECRPullThroughCacheSecretsNamespace = "ecr-pullthroughcache"

	// AWSRuntimePullThroughCacheRuleSegment is the ECR pull-through rule path segment (rule prefix ends here).
	// Every segment after this prefix is the upstream repository name, so the cache path cannot extend past it.
	AWSRuntimePullThroughCacheRuleSegment = "rt"

	// ECRPullThroughCacheRulePrefixMaxLen is the AWS limit on ecrRepositoryPrefix for pull-through cache rules.
	ECRPullThroughCacheRulePrefixMaxLen = 30
)

// RuntimePullThroughCachePrefix returns the ECR repository prefix for a project's runtime pull-through cache.
// It is the pull-through cache rule prefix. ECR forwards every path segment after that prefix to the upstream registry.
func RuntimePullThroughCachePrefix(projectID string) string {
	return RuntimePullThroughCacheRulePrefix(projectID)
}

// RuntimePullThroughCacheRulePrefix returns the ECR pull-through cache rule prefix (AWS max 30 characters).
func RuntimePullThroughCacheRulePrefix(projectID string) string {
	projectID = strings.TrimSpace(projectID)
	if projectID == "" {
		return ""
	}
	return ProductSlug + "/" + projectID + "/" + AWSRuntimePullThroughCacheRuleSegment
}

const (
	ModelRevision = "latest"
)

const (
	ServiceMinInstances = 1
	ServiceMaxInstances = 1

	EndpointPathPrefix = "/"

	DefaultRateLimitPerMin = 60

	// DefaultEdgeWAFRateLimitPerFiveMin is the WAF rate-based rule limit (requests per 5 minutes per IP).
	DefaultEdgeWAFRateLimitPerFiveMin = 2000

	// ServiceAuthListenPort is the ALB-facing port for lvx-auth on service instances.
	// Inference (vLLM) stays on the catalog container_port (typically 8000).
	ServiceAuthListenPort = 8080
)

const (
	EC2TempWorkerInstanceTypeModelStaging = "c6in.4xlarge" // preferred CPU-only model staging worker.
	EC2TempWorkerWaitInterval             = 30 * time.Second
	EC2TempWorkerActivePollInterval       = 10 * time.Second // poll while staging tasks are RUNNING
	EC2TempWorkerEBSVolumeGiB             = int32(500)
	EC2TempWorkerMaxWait                  = 3 * time.Hour
)

// Project storage S3 key layout
//
// Models (deliverables):
//
//	models/<model-artifact-id>/                              - model files root
//	models/<model-artifact-id>/.lvx-deploy/manifest.json     - content index / integrity
//
// Ephemeral task scratch (reclaimed on success; wiped on component delete):
//
//	.lvx-deploy/tasks/model/<model-id>/progress.json
//	.lvx-deploy/tasks/image/<image-id>/build-task.json
//
// Queues:
//
//	.lvx-deploy/model-staging-queue.json
//
// Workers:
//
//	.lvx-deploy/workers/model-staging/<worker-id>.json
//	.lvx-deploy/workers/image-build/<image-id>.json
//
// Service auth (edge allowlist metadata; no plaintext tokens):
//
//	.lvx-deploy/auth/<service-id>.json
//
// AMI bake binaries:
//
//	.lvx-deploy/binaries/lvx-auth-amd64
//	.lvx-deploy/binaries/lvx-auth-arm64
const (
	AWSStorageBucketNameFmt = ProductSlug + "-%s-%s-%s" // args: accountID, region, projectID.

	AWSControlPathPrefix = "." + ProductSlug // e.g. ".lvx-deploy"

	AWSControlPrefix = AWSControlPathPrefix + "/"

	// ServiceBootstrapHTTPPathPrefix is the ALB listener path prefix for thin-boot routing.
	ServiceBootstrapHTTPPathPrefix = "/" + AWSControlPathPrefix + "/bootstrap/"

	AWSModelArtifactPrefixFmt = "models/%s/" // arg: LVX model ID (e.g. "mdl-xxxxxxxx").

	S3KeyModelPrefix = "models/%s/"

	S3KeyTaskModelPrefix = AWSControlPrefix + "tasks/model/%s/"
	S3KeyTaskImagePrefix = AWSControlPrefix + "tasks/image/%s/"

	S3KeyModelStagingProgress = AWSControlPrefix + "tasks/model/%s/progress.json"
	S3KeyModelManifest        = "models/%s/" + AWSControlPathPrefix + "/manifest.json"
	S3KeyModelStagingQueue    = AWSControlPrefix + "model-staging-queue.json"
	S3KeyImageBuildTask       = AWSControlPrefix + "tasks/image/%s/build-task.json"
	S3KeyModelWorkerHeartbeat = AWSControlPrefix + "workers/model-staging/%s.json"
	S3KeyImageBuildHeartbeat  = AWSControlPrefix + "workers/image-build/%s.json"
	S3KeyServiceAuthParent    = AWSControlPrefix + "auth/"
	S3KeyServiceAuthManifest  = AWSControlPrefix + "auth/%s.json"
	S3KeyLvxAuthBinary        = AWSControlPrefix + "binaries/lvx-auth-%s" // arch: amd64|arm64
)

// ProjectCredentialSecretName returns the Secrets Manager name for a project credential
// stored under the LVX Deploy namespace, e.g. lvx-deploy/prj-abc/hugging-face.
func ProjectCredentialSecretName(projectID, credentialKind string) string {
	return fmt.Sprintf("%s/%s/%s", ProductSlug, projectID, credentialKind)
}

// ProjectKeySecretName returns the Secrets Manager name for an API key secret,
// e.g. lvx-deploy/prj-abc/keys/key-abc123.
func ProjectKeySecretName(projectID, keyID string) string {
	return fmt.Sprintf("%s/%s/keys/%s", ProductSlug, projectID, keyID)
}

func cloudWatchLogGroup(projectID, suffix string) string {
	return fmt.Sprintf("/%s/%s/%s", ProductSlug, projectID, suffix)
}

// CloudWatchLogGroupIAMResource returns the IAM log-group ARN for a project log group.
func CloudWatchLogGroupIAMResource(projectID, suffix string) string {
	return fmt.Sprintf("arn:aws:logs:*:*:log-group:%s", cloudWatchLogGroup(projectID, suffix))
}

// CloudWatchModelStagingLogGroup returns the CloudWatch log group for model staging workers.
func CloudWatchModelStagingLogGroup(projectID string) string {
	return cloudWatchLogGroup(projectID, "model-staging")
}

// CloudWatchImageBuildLogGroup returns the CloudWatch log group for image build workers.
func CloudWatchImageBuildLogGroup(projectID string) string {
	return cloudWatchLogGroup(projectID, "image-build")
}

// CloudWatchServiceLogGroup returns the CloudWatch log group for a service's EC2 instances.
func CloudWatchServiceLogGroup(projectID, serviceID string) string {
	return cloudWatchLogGroup(projectID, "service/"+serviceID)
}

// CloudWatchServiceUsageLogGroup returns the CloudWatch log group for a service's
// inference usage events. It is separate from the operational service log group so
// each can have its own retention.
func CloudWatchServiceUsageLogGroup(projectID, serviceID string) string {
	return cloudWatchLogGroup(projectID, "service/"+serviceID+"/usage")
}

// CloudWatch staging/build log groups share a short retention; service logs are kept longer.
const (
	CloudWatchStagingLogRetentionDays int32 = 3
	CloudWatchServiceLogRetentionDays int32 = 7
)

// DockerHubPullThroughCacheSecretName returns the Secrets Manager name for Docker Hub
// credentials used by ECR pull-through cache. AWS requires the ecr-pullthroughcache/
// prefix; the path uses the same lvx-deploy/{project}/{kind} layout as other credentials.
func DockerHubPullThroughCacheSecretName(projectID string) string {
	return ECRPullThroughCacheSecretsNamespace + "/" + ProjectCredentialSecretName(projectID, ProjectSecretDockerHubSuffix)
}

// ServiceBootstrapHTTPPath returns the ALB bootstrap path for a service ID.
func ServiceBootstrapHTTPPath(serviceID string) string {
	return ServiceBootstrapHTTPPathPrefix + serviceID
}

// ServiceAWSResourceName returns the canonical AWS name for service-scoped resources
// (Auto Scaling group, launch template, security group, IAM role, target group).
func ServiceAWSResourceName(projectID, serviceID string) string {
	projectID = strings.TrimSpace(projectID)
	serviceID = strings.TrimSpace(serviceID)
	if projectID == "" || serviceID == "" {
		return ""
	}
	return AWSNamePrefix + "-" + projectID + "-" + serviceID
}

// ServiceIDFromAWSResourceName extracts a service ID from a service-scoped AWS resource name.
// Accepts the project-scoped lvx-{projectID}-{serviceID} form.
func ServiceIDFromAWSResourceName(name string) string {
	name = strings.TrimSpace(name)
	if name == "" {
		return ""
	}
	prefix := AWSNamePrefix + "-"
	if !strings.HasPrefix(name, prefix) {
		return ""
	}
	rest := strings.TrimPrefix(name, prefix)
	if i := strings.Index(rest, "-srv-"); i >= 0 {
		projectPart := rest[:i]
		servicePart := rest[i+1:]
		if strings.HasPrefix(projectPart, "prj-") && strings.HasPrefix(servicePart, "srv-") {
			return servicePart
		}
	}
	return ""
}
