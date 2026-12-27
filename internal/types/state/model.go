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

type Model struct {
	Component `yaml:",inline" json:",inline"`

	Status ModelStatus `json:"status" yaml:"status"`

	Source  common.ModelSource `json:"source" yaml:"source"`
	Staging ModelStaging       `json:"staging" yaml:"staging"`

	AWS *ModelAWS `json:"aws,omitempty" yaml:"aws,omitempty"`
}

type ModelAWS struct {
	DeployJournal *AWSDeployJournal `json:"deploy_journal,omitempty" yaml:"deploy_journal,omitempty"`
}

type ModelStatus string

const (
	ModelStatusReady    ModelStatus = "READY"
	ModelStatusStaging  ModelStatus = "STAGING"
	ModelStatusError    ModelStatus = "ERROR"
	ModelStatusDeleting ModelStatus = "DELETING"
)

type ModelStaging struct {
	Status      common.StagingTaskStatus    `json:"status" yaml:"status"`
	Phase       common.StagingPhase         `json:"phase" yaml:"phase"`
	TaskID      string                      `json:"task_id" yaml:"task_id"`
	QueueURI    string                      `json:"queue_uri" yaml:"queue_uri"`
	Destination common.StagingDestinationS3 `json:"destination" yaml:"destination"`
	Progress    common.StagingProgress      `json:"progress" yaml:"progress"`
	Error       *common.StagingError        `json:"error,omitempty" yaml:"error,omitempty"`
	StartedAt   *time.Time                  `json:"started_at" yaml:"started_at"`
	CompletedAt *time.Time                  `json:"completed_at" yaml:"completed_at"`
	UpdatedAt   *time.Time                  `json:"updated_at" yaml:"updated_at"`
}
