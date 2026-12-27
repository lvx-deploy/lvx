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

package state

import (
	"time"

	"lvx-deploy/internal/types/common"
)

type Image struct {
	Component `yaml:",inline" json:",inline"`
	// BundleName is a human-readable bake identity (model/runtime/architecture),
	// copied from plan.resolved at build time.
	BundleName string `json:"bundle_name,omitempty" yaml:"bundle_name,omitempty"`

	Status ImageStatus `json:"status" yaml:"status"`

	ModelID      string `json:"model_id" yaml:"model_id"`
	InstanceType string `json:"instance_type" yaml:"instance_type"`
	Architecture string `json:"architecture,omitempty" yaml:"architecture,omitempty"`
	Accelerator  string `json:"accelerator,omitempty" yaml:"accelerator,omitempty"`

	Build ImageBuild `json:"build" yaml:"build"`

	AWS *ImageAWS `json:"aws,omitempty" yaml:"aws,omitempty"`
}

type ImageAWS struct {
	DeployJournal *AWSDeployJournal `json:"deploy_journal,omitempty" yaml:"deploy_journal,omitempty"`
}

type ImageStatus string

const (
	ImageStatusPending  ImageStatus = "PENDING"
	ImageStatusBuilding ImageStatus = "BUILDING"
	ImageStatusReady    ImageStatus = "READY"
	ImageStatusStale    ImageStatus = "STALE"
	ImageStatusError    ImageStatus = "ERROR"
	ImageStatusDeleting ImageStatus = "DELETING"
)

// ImageBuildInputs records the effective settings when a worker starts. The
// identity binds the pinned model, runtime and serving integration across retries.
type ImageBuildInputs struct {
	Identity     string             `json:"identity" yaml:"identity"`
	Fingerprint  string             `json:"fingerprint" yaml:"fingerprint"`
	InstanceType string             `json:"instance_type" yaml:"instance_type"`
	Attempt      int                `json:"attempt" yaml:"attempt"`
	RuntimeArgs  common.RuntimeArgs `json:"runtime_args,omitempty" yaml:"runtime_args,omitempty"`
}

// ImageBuildRecovery holds the previous attempt and its bounded failure marker
// for a Local recommendation or a Community draft after a successful retry.
type ImageBuildRecovery struct {
	Failure  string           `json:"failure" yaml:"failure"`
	Previous ImageBuildInputs `json:"previous" yaml:"previous"`
}

type ImageBuild struct {
	Inputs      *ImageBuildInputs             `json:"inputs,omitempty" yaml:"inputs,omitempty"`
	Recovery    *ImageBuildRecovery           `json:"recovery,omitempty" yaml:"recovery,omitempty"`
	Status      common.StagingTaskStatus      `json:"status" yaml:"status"`
	Phase       common.StagingPhase           `json:"phase" yaml:"phase"`
	TaskID      string                        `json:"task_id,omitempty" yaml:"task_id,omitempty"`
	Worker      *common.StagingWorkerSnapshot `json:"worker,omitempty" yaml:"worker,omitempty"`
	Destination ImageDestination              `json:"destination" yaml:"destination"`
	Progress    common.StagingProgress        `json:"progress" yaml:"progress"`
	Error       *common.StagingError          `json:"error,omitempty" yaml:"error,omitempty"`
	StartedAt   *time.Time                    `json:"started_at,omitempty" yaml:"started_at,omitempty"`
	CompletedAt *time.Time                    `json:"completed_at,omitempty" yaml:"completed_at,omitempty"`
	UpdatedAt   *time.Time                    `json:"updated_at,omitempty" yaml:"updated_at,omitempty"`
}

// PhaseLabel returns the best available human-readable build phase for status messages.
func (b ImageBuild) PhaseLabel() string {
	if b.Progress.Phase != "" {
		return string(b.Progress.Phase)
	}
	if b.Phase != "" {
		return string(b.Phase)
	}
	return string(b.Status)
}

// ErrorDetailSuffix returns compact build failure lines for user-facing errors.
// Full bounded worker evidence is available through `lvx staging -v`.
func (b ImageBuild) ErrorDetailSuffix() string {
	var detail string
	if msg := common.ImageBuildFailureSummary(b.Error); msg != "" {
		detail += "\n\n" + msg
	}
	if link := common.ImageBuildFailureLogLine(b.Error); link != "" {
		detail += "\n" + link
	}
	return detail
}

// CanRetune excludes in-flight work and artifacts that require cleanup.
func (si Image) CanRetune() bool {
	return si.Status == ImageStatusError && (si.Build.Status == common.StagingTaskStatusFailed || si.Build.Status == common.StagingTaskStatusCancelled) &&
		!ImageBuildActive(si) && si.Build.Destination.AMIID == "" && len(si.Build.Destination.RootSnapshotIDs) == 0 &&
		!si.HasPendingDeletion()
}

func (si Image) HasPendingDeletion() bool {
	return si.AWS != nil && si.AWS.DeployJournal != nil && si.AWS.DeployJournal.Operation == OperationDelete
}

// ImageBuildActive reports whether the image has a queued or running build task
// or a live build worker. BUILDING with neither is a placeholder from a deploy
// that stopped before launch and is not in-flight work.
func ImageBuildActive(si Image) bool {
	switch si.Build.Status {
	case common.StagingTaskStatusQueued, common.StagingTaskStatusRunning:
		return true
	default:
	}
	return ImageBuildHasWorker(si)
}

// ImageBuildHasWorker reports whether state records a live build worker instance.
func ImageBuildHasWorker(si Image) bool {
	return workerInstanceActive(si.Build.Worker)
}

// ImageDestination holds provider-specific built artifact references.
type ImageDestination struct {
	Provider        string   `json:"provider" yaml:"provider"`
	AMIID           string   `json:"ami_id,omitempty" yaml:"ami_id,omitempty"`
	RootSnapshotIDs []string `json:"root_snapshot_ids,omitempty" yaml:"root_snapshot_ids,omitempty"`
	Fingerprint     string   `json:"fingerprint,omitempty" yaml:"fingerprint,omitempty"`
	BuiltAt         string   `json:"built_at,omitempty" yaml:"built_at,omitempty"`

	// ModelAcquisition mirrors the image build task (s3_cached vs hugging_face).
	ModelAcquisition string `json:"model_acquisition,omitempty" yaml:"model_acquisition,omitempty"`

	ContainerPort       int    `json:"container_port,omitempty" yaml:"container_port,omitempty"`
	ListenPort          int    `json:"listen_port,omitempty" yaml:"listen_port,omitempty"` // ALB → lvx-auth
	ContainerHealthPath string `json:"container_health_path,omitempty" yaml:"container_health_path,omitempty"`
	// LaunchCommand is the service thin-boot shell command (e.g. "docker start lvx-srv").
	LaunchCommand string `json:"launch_command,omitempty" yaml:"launch_command,omitempty"`
}
