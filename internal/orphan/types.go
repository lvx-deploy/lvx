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

package orphan

// Reason describes why a resource is considered orphaned.
type Reason string

const (
	ReasonNetworkNotInState    Reason = "network_not_in_state"
	ReasonMissingServiceIDTag  Reason = "missing_service_id_tag"
	ReasonMissingEndpointIDTag Reason = "missing_endpoint_id_tag"
	ReasonMissingImageIDTag    Reason = "missing_image_id_tag"
	ReasonServiceIDNotInState  Reason = "service_id_not_in_state"
	ReasonEndpointIDNotInState Reason = "endpoint_id_not_in_state"
	// ReasonImageIDNotInState is used when an AMI's lvx-deploy:image_id tag
	// does not correspond to a known image in lvx-state.yaml.
	ReasonImageIDNotInState Reason = "image_id_not_in_state"
	// ReasonEphemeralWorkerTimeout is used when an ephemeral staging worker instance
	// belongs to a known service but has been running longer than the maximum allowed
	// staging window, indicating it is stuck rather than actively working.
	ReasonEphemeralWorkerTimeout Reason = "ephemeral_worker_timeout"
	// ReasonProjectStorageNotInState is used when a tagged project storage bucket exists
	// in AWS but is not recorded in lvx-state.yaml.
	ReasonProjectStorageNotInState Reason = "project_storage_not_in_state"
	// ReasonDockerHubSecretNotInState is used when a tagged Docker Hub secret exists in
	// AWS but is not recorded in lvx-state.yaml.
	ReasonDockerHubSecretNotInState Reason = "docker_hub_secret_not_in_state"
	// ReasonHuggingFaceSecretNotInState is used when a tagged Hugging Face secret exists
	// in AWS but is not recorded in lvx-state.yaml.
	ReasonHuggingFaceSecretNotInState Reason = "hugging_face_secret_not_in_state"
	// ReasonKeySecretNotInState is used when a tagged API key secret exists in AWS but
	// is not recorded in lvx-state.yaml.
	ReasonKeySecretNotInState Reason = "key_secret_not_in_state"
	// ReasonSurplusInternetGateway is used when a tagged network IGW exists but is not
	// the canonical internet gateway recorded in state.
	ReasonSurplusInternetGateway Reason = "surplus_internet_gateway"
	// ReasonSurplusRouteTable is used when a tagged network route table exists but is not
	// recorded in state and has no subnet associations.
	ReasonSurplusRouteTable Reason = "surplus_route_table"
	// ReasonModelNotInState is used when a model artifact prefix exists under the project
	// storage bucket but no matching model remains in lvx-state.yaml.
	ReasonModelNotInState Reason = "model_not_in_state"
	// ReasonStaleStagingTask is used when a component remains in state (typically READY)
	// but ephemeral task scratch under .lvx-deploy/tasks/ was not reclaimed.
	ReasonStaleStagingTask Reason = "stale_staging_task"
	// ReasonExpectedArtifactMissing is used when state marks a model READY but the
	// expected S3 deliverable prefix is empty or absent.
	ReasonExpectedArtifactMissing Reason = "expected_artifact_missing"
	// ReasonCertificateNotInState is used when a tagged ACM certificate exists for the
	// project but its ARN is not recorded on network.aws.edge.certificates in state.
	ReasonCertificateNotInState Reason = "certificate_not_in_state"
	// ReasonBootstrapStackRemaining is used when the bootstrap CloudFormation stack
	// still exists after all other project cloud resources are gone.
	ReasonBootstrapStackRemaining Reason = "bootstrap_stack_remaining"
)

// Record describes one orphaned cloud resource.
type Record struct {
	Provider      string            `json:"provider" yaml:"provider"`
	Region        string            `json:"region" yaml:"region"`
	Service       string            `json:"service" yaml:"service"`
	ResourceType  string            `json:"resource_type" yaml:"resource_type"`
	ResourceID    string            `json:"resource_id" yaml:"resource_id"`
	Name          string            `json:"name,omitempty" yaml:"name,omitempty"`
	ComponentID   string            `json:"component_id,omitempty" yaml:"component_id,omitempty"`
	Reason        Reason            `json:"reason" yaml:"reason"`
	DeletionOrder int               `json:"deletion_order" yaml:"deletion_order"`
	Tags          map[string]string `json:"tags,omitempty" yaml:"tags,omitempty"`
}

// ScanResult is the phase-1 output for orphan discovery.
type ScanResult struct {
	Provider    string   `json:"provider" yaml:"provider"`
	Region      string   `json:"region" yaml:"region"`
	ProjectID   string   `json:"project_id" yaml:"project_id"`
	Scanned     int      `json:"scanned" yaml:"scanned"`
	OrphanCount int      `json:"orphan_count" yaml:"orphan_count"`
	Records     []Record `json:"records" yaml:"records"`
}
