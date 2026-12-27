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

package common

import (
	"encoding/json"
	"fmt"
	"time"
)

// ==============================================================================
// Shared staging queue / task / worker types
//
// These types are used in two places:
//
//  1. S3 project bucket queue files, for example:
//     .lvx-deploy/model-staging-queue.json
//     Ephemeral progress lives under .lvx-deploy/tasks/{kind}/{component-id}/.
//
//  2. lvx-state.yaml snapshots, for example:
//     provider.aws.temp_ec2_workers.model_staging
//
// The queue is the orchestration record.
// Model/image state is the artifact/build record.
// ==============================================================================

type StagingTaskType string

const (
	StagingTaskTypeModel      StagingTaskType = "model-staging"
	StagingTaskTypeImageBuild StagingTaskType = "image-build"
)

type StagingSourceType string

const (
	StagingSourceTypeHuggingFace StagingSourceType = "hugging_face"
	StagingSourceTypeDockerHub   StagingSourceType = "docker_hub"
)

// Image model acquisition modes persisted on image build tasks.
const (
	ImageModelAcquisitionS3Cached    = "s3_cached"
	ImageModelAcquisitionHuggingFace = "hugging_face"
)

type StagingDestinationType string

const (
	StagingDestinationTypeS3  StagingDestinationType = "s3"
	StagingDestinationTypeECR StagingDestinationType = "ecr"
	StagingDestinationTypeAMI StagingDestinationType = "ami"
)

type StagingTaskStatus string

const (
	StagingTaskStatusQueued    StagingTaskStatus = "QUEUED"
	StagingTaskStatusRunning   StagingTaskStatus = "RUNNING"
	StagingTaskStatusSucceeded StagingTaskStatus = "SUCCEEDED"
	StagingTaskStatusFailed    StagingTaskStatus = "FAILED"
	StagingTaskStatusCancelled StagingTaskStatus = "CANCELLED"
)

type StagingPhase string

const (
	StagingPhasePending     StagingPhase = "PENDING"
	StagingPhaseBooting     StagingPhase = "BOOTING"
	StagingPhaseResolving   StagingPhase = "RESOLVING"
	StagingPhaseDownloading StagingPhase = "DOWNLOADING"
	StagingPhaseUploading   StagingPhase = "UPLOADING"
	StagingPhaseWarming     StagingPhase = "WARMING"
	StagingPhaseVerifying   StagingPhase = "VERIFYING"
	StagingPhaseCompleted   StagingPhase = "COMPLETED"
)

type StagingQueue struct {
	Version int             `json:"version" yaml:"version"`
	ID      string          `json:"id" yaml:"id"`
	Type    StagingTaskType `json:"type" yaml:"type"`

	Worker *StagingWorkerSnapshot `json:"worker,omitempty" yaml:"worker,omitempty"`
	Tasks  []StagingTask          `json:"tasks" yaml:"tasks"`

	CreatedAt *time.Time `json:"created_at,omitempty" yaml:"created_at,omitempty"`
	UpdatedAt *time.Time `json:"updated_at,omitempty" yaml:"updated_at,omitempty"`
}

type StagingTask struct {
	ID     string            `json:"id" yaml:"id"`
	Type   StagingTaskType   `json:"type" yaml:"type"`
	Status StagingTaskStatus `json:"status" yaml:"status"`
	Phase  StagingPhase      `json:"phase" yaml:"phase"`

	// Asset IDs vary by Type: model-staging uses ModelID; image-build uses ImageID (and ModelID links).
	ModelID string `json:"model_id,omitempty" yaml:"model_id,omitempty"`
	ImageID string `json:"image_id,omitempty" yaml:"image_id,omitempty"`

	Source      StagingTaskSource      `json:"source" yaml:"source"`
	Destination StagingTaskDestination `json:"destination" yaml:"destination"`

	Progress StagingProgress `json:"progress" yaml:"progress"`
	Error    *StagingError   `json:"error,omitempty" yaml:"error,omitempty"`

	// Attempt counts how many attempts have been started (1 = first try).
	Attempt int `json:"attempt,omitempty" yaml:"attempt,omitempty"`

	// LogStreamName is the CloudWatch log stream for this task's worker output.
	// Model staging sets <model-id>-<attempt>; image build assigns
	// <image-name>-<image-id>-<attempt> before launch (name optional, attempt zero-padded).
	LogStreamName string `json:"log_stream_name,omitempty" yaml:"log_stream_name,omitempty"`

	CreatedAt   *time.Time `json:"created_at,omitempty" yaml:"created_at,omitempty"`
	StartedAt   *time.Time `json:"started_at,omitempty" yaml:"started_at,omitempty"`
	CompletedAt *time.Time `json:"completed_at,omitempty" yaml:"completed_at,omitempty"`
	UpdatedAt   *time.Time `json:"updated_at,omitempty" yaml:"updated_at,omitempty"`
}

type StagingTaskSource struct {
	Type StagingSourceType `json:"type" yaml:"type"`

	HuggingFace *ModelSourceHuggingFace `json:"hugging_face,omitempty" yaml:"hugging_face,omitempty"`
	DockerHub   *RuntimeSourceDockerHub `json:"docker_hub,omitempty" yaml:"docker_hub,omitempty"`
}

type StagingTaskDestination struct {
	Type StagingDestinationType `json:"type" yaml:"type"`

	S3  *StagingDestinationS3  `json:"s3,omitempty" yaml:"s3,omitempty"`
	ECR *StagingDestinationECR `json:"ecr,omitempty" yaml:"ecr,omitempty"`
	AMI *StagingDestinationAMI `json:"ami,omitempty" yaml:"ami,omitempty"`
}

// StagingDestinationAMI holds build inputs and the resulting AMI reference.
type StagingDestinationAMI struct {
	Provider        string   `json:"provider" yaml:"provider"`
	AMIID           string   `json:"ami_id,omitempty" yaml:"ami_id,omitempty"`
	PendingAMIID    string   `json:"pending_ami_id,omitempty" yaml:"pending_ami_id,omitempty"`
	RootSnapshotIDs []string `json:"root_snapshot_ids,omitempty" yaml:"root_snapshot_ids,omitempty"`
	Fingerprint     string   `json:"fingerprint,omitempty" yaml:"fingerprint,omitempty"`
	BuiltAt         string   `json:"built_at,omitempty" yaml:"built_at,omitempty"`
	InstanceType    string   `json:"instance_type,omitempty" yaml:"instance_type,omitempty"`
	Architecture    string   `json:"architecture,omitempty" yaml:"architecture,omitempty"`
	Accelerator     string   `json:"accelerator,omitempty" yaml:"accelerator,omitempty"`
	Region          string   `json:"region,omitempty" yaml:"region,omitempty"`

	ModelS3Prefix        string       `json:"model_s3_prefix,omitempty" yaml:"model_s3_prefix,omitempty"`
	ModelAcquisition     string       `json:"model_acquisition,omitempty" yaml:"model_acquisition,omitempty"`
	ModelSource          *ModelSource `json:"model_source,omitempty" yaml:"model_source,omitempty"`
	ModelManifestKey     string       `json:"model_manifest_key,omitempty" yaml:"model_manifest_key,omitempty"`
	StagingModelID       string       `json:"staging_model_id,omitempty" yaml:"staging_model_id,omitempty"`
	CachedImageURI       string       `json:"cached_image_uri,omitempty" yaml:"cached_image_uri,omitempty"`
	RuntimeType          string       `json:"runtime_type,omitempty" yaml:"runtime_type,omitempty"` // e.g. vllm
	RuntimeDigest        string       `json:"runtime_digest,omitempty" yaml:"runtime_digest,omitempty"`
	RuntimeTag           string       `json:"runtime_tag,omitempty" yaml:"runtime_tag,omitempty"`
	RuntimeUpstreamRef   string       `json:"runtime_upstream_ref,omitempty" yaml:"runtime_upstream_ref,omitempty"`
	RuntimeFullSizeBytes int64        `json:"runtime_full_size_bytes,omitempty" yaml:"runtime_full_size_bytes,omitempty"`

	ContainerPort         int      `json:"container_port,omitempty" yaml:"container_port,omitempty"`
	ListenPort            int      `json:"listen_port,omitempty" yaml:"listen_port,omitempty"` // ALB → lvx-auth
	ContainerHealthPath   string   `json:"container_health_path,omitempty" yaml:"container_health_path,omitempty"`
	ContainerStartCommand []string `json:"container_start_command,omitempty" yaml:"container_start_command,omitempty"`
	LaunchCommand         string   `json:"launch_command,omitempty" yaml:"launch_command,omitempty"`

	// BundleName is the human-readable bake identity (model/runtime/architecture).
	BundleName string `json:"bundle_name,omitempty" yaml:"bundle_name,omitempty"`
}

type StagingDestinationS3 struct {
	BucketName string `json:"bucket_name" yaml:"bucket_name"`
	Prefix     string `json:"prefix" yaml:"prefix"`
	URI        string `json:"uri" yaml:"uri"`

	ManifestKey string `json:"manifest_key" yaml:"manifest_key"`
	ProgressKey string `json:"progress_key,omitempty" yaml:"progress_key,omitempty"`
}

type StagingDestinationECR struct {
	Provider               StagingDestinationECRProvider `json:"provider" yaml:"provider"`
	RegistryURI            string                        `json:"registry_uri" yaml:"registry_uri"`
	PullThroughCachePrefix string                        `json:"pull_through_cache_prefix" yaml:"pull_through_cache_prefix"`

	// CachedImageURI is the image URI LVX Deploy services should pull.
	// Example:
	// 123456789012.dkr.ecr.us-west-2.amazonaws.com/lvx-deploy/prj-abc/rt/vllm/vllm-openai:v0.8.5
	CachedImageURI string `json:"cached_image_uri" yaml:"cached_image_uri"`
}

type StagingDestinationECRProvider string

const (
	StagingDestinationECRProviderAWSPullThroughCache StagingDestinationECRProvider = "aws_ecr_pull_through_cache"
)

type StagingProgress struct {
	Phase   StagingPhase `json:"phase" yaml:"phase"`
	Percent int          `json:"percent" yaml:"percent"`

	// Total is the total expected artifact/image work, when known.
	Total StagingProgressAmount `json:"total" yaml:"total"`

	// Downloaded and Uploaded are mainly used by model staging.
	Downloaded StagingProgressAmount `json:"downloaded,omitempty" yaml:"downloaded,omitempty"`
	Uploaded   StagingProgressAmount `json:"uploaded,omitempty" yaml:"uploaded,omitempty"`

	Message string `json:"message,omitempty" yaml:"message,omitempty"`

	// Step and Steps are the fixed image build checklist index (1..12) and total (12).
	Step  int `json:"step,omitempty" yaml:"step,omitempty"`
	Steps int `json:"steps,omitempty" yaml:"steps,omitempty"`

	// Checklist records observed step states; parallel work can finish out of order.
	Checklist []ImageBuildStepProgress `json:"checklist,omitempty" yaml:"checklist,omitempty"`
	Activity  string                   `json:"activity,omitempty" yaml:"activity,omitempty"`

	UpdatedAt *time.Time `json:"updated_at,omitempty" yaml:"updated_at,omitempty"`
}

type ImageBuildStepProgress struct {
	Step    int    `json:"step" yaml:"step"`
	Status  string `json:"status" yaml:"status"` // running, completed, skipped
	Message string `json:"message" yaml:"message"`
}

type StagingProgressAmount struct {
	Bytes int64 `json:"bytes,omitempty" yaml:"bytes,omitempty"`
	Files int   `json:"files,omitempty" yaml:"files,omitempty"`

	StartedAt   *time.Time `json:"started_at,omitempty" yaml:"started_at,omitempty"`
	CompletedAt *time.Time `json:"completed_at,omitempty" yaml:"completed_at,omitempty"`
}

type StagingError struct {
	Code      string                   `json:"code,omitempty" yaml:"code,omitempty"`
	Summary   string                   `json:"summary,omitempty" yaml:"summary,omitempty"`
	Message   string                   `json:"message" yaml:"message"`
	Retryable bool                     `json:"retryable" yaml:"retryable"`
	Container *StagingContainerFailure `json:"container,omitempty" yaml:"container,omitempty"`
	// Diagnostics preserve bounded worker evidence after the ephemeral instance exits.
	Diagnostics []string `json:"diagnostics,omitempty" yaml:"diagnostics,omitempty"`
}

// UnmarshalJSON accepts numeric error codes emitted by older image workers,
// including HTTP status codes, so failed tasks can be reconciled and retried.
func (e *StagingError) UnmarshalJSON(data []byte) error {
	type stagingError StagingError
	var wire struct {
		*stagingError
		Code json.RawMessage `json:"code"`
	}
	wire.stagingError = (*stagingError)(e)
	if err := json.Unmarshal(data, &wire); err != nil {
		return err
	}
	if len(wire.Code) == 0 || string(wire.Code) == "null" {
		e.Code = ""
		return nil
	}
	if err := json.Unmarshal(wire.Code, &e.Code); err == nil {
		return nil
	}
	var number json.Number
	if err := json.Unmarshal(wire.Code, &number); err != nil {
		return fmt.Errorf("decode staging error code: %w", err)
	}
	e.Code = number.String()
	return nil
}

// StagingContainerFailure is structured startup state captured before an
// ephemeral image-build worker exits. Pointer scalar fields preserve the
// distinction between a known false/zero value and unavailable Docker state.
type StagingContainerFailure struct {
	Status    string `json:"status,omitempty" yaml:"status,omitempty"`
	ExitCode  *int   `json:"exit_code,omitempty" yaml:"exit_code,omitempty"`
	OOMKilled *bool  `json:"oom_killed,omitempty" yaml:"oom_killed,omitempty"`
}

type StagingWorkerStatus string

const (
	StagingWorkerStatusIdle     StagingWorkerStatus = "IDLE"
	StagingWorkerStatusRunning  StagingWorkerStatus = "RUNNING"
	StagingWorkerStatusStopping StagingWorkerStatus = "STOPPING"
	StagingWorkerStatusStopped  StagingWorkerStatus = "STOPPED"
	StagingWorkerStatusError    StagingWorkerStatus = "ERROR"
)

type StagingWorkerSnapshot struct {
	ID     string              `json:"id" yaml:"id"`
	Type   StagingTaskType     `json:"type" yaml:"type"`
	Status StagingWorkerStatus `json:"status" yaml:"status"`

	Provider string `json:"provider,omitempty" yaml:"provider,omitempty"` // e.g. aws

	InstanceID   string `json:"instance_id,omitempty" yaml:"instance_id,omitempty"`
	InstanceType string `json:"instance_type,omitempty" yaml:"instance_type,omitempty"`

	CurrentTaskID string `json:"current_task_id,omitempty" yaml:"current_task_id,omitempty"`
	QueueURI      string `json:"queue_uri,omitempty" yaml:"queue_uri,omitempty"`

	LaunchedAt      *time.Time `json:"launched_at,omitempty" yaml:"launched_at,omitempty"`
	LastHeartbeatAt *time.Time `json:"last_heartbeat_at,omitempty" yaml:"last_heartbeat_at,omitempty"`
	StoppedAt       *time.Time `json:"stopped_at,omitempty" yaml:"stopped_at,omitempty"`
	UpdatedAt       *time.Time `json:"updated_at,omitempty" yaml:"updated_at,omitempty"`

	LogGroupName  string `json:"log_group_name,omitempty"  yaml:"log_group_name,omitempty"`
	LogStreamName string `json:"log_stream_name,omitempty" yaml:"log_stream_name,omitempty"`

	// Phase and BootMessage are populated from the worker S3 heartbeat while the
	// worker is booting or before a task transitions to RUNNING.
	Phase       StagingPhase `json:"phase,omitempty" yaml:"phase,omitempty"`
	BootMessage string       `json:"boot_message,omitempty" yaml:"boot_message,omitempty"`

	Error *StagingError `json:"error,omitempty" yaml:"error,omitempty"`
}
