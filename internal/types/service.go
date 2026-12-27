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

package types

import (
	"fmt"

	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

// Service is the merged runtime representation of a service component.
type Service struct {
	OnDeploy common.Action

	ID string

	Plan       ServiceConfig
	BoundImage BoundImageSnapshot
	State      ServiceState

	Meta common.ComponentMeta
}

// DisplayName returns the friendly service name when set, otherwise the service ID.
func (s Service) DisplayName() string {
	if s.Plan.Name != "" {
		return s.Plan.Name
	}
	return s.ID
}

// Label returns a user-facing identifier as "name (id)" when name is set, otherwise id.
func (s Service) Label() string {
	if s.Plan.Name != "" {
		return fmt.Sprintf("%s (%s)", s.Plan.Name, s.ID)
	}
	return s.ID
}

// ServiceConfig is the service plan persisted in lvx-plan.yaml.
type ServiceConfig struct {
	Name string
	Desc string

	ImageID            string
	InstanceType       string
	GPU                *plan.ImageGPU
	Architecture       string
	Accelerator        string
	TensorParallelSize int
	Scaling            plan.ServiceScaling
	// Logging is resolved at merge time (EffectiveServiceLogging).
	Logging plan.ServiceLogging
}

// BoundImageSnapshot captures deploy-time fields from the linked image build.
// Populated from image_id at merge time; not serialized to plan or state.
type BoundImageSnapshot struct {
	AMIID        string
	InstanceType string

	ContainerPort       int
	ListenPort          int // ALB-facing lvx-auth port (defaults.ServiceAuthListenPort)
	ContainerHealthPath string
	LaunchCommand       string
}

type ServiceState struct {
	Status                 state.ServiceStatus
	DeployJournal          *state.AWSDeployJournal
	ReconciledScaling      *state.ServiceReconciledScaling
	ReconciledLogging      *state.ServiceReconciledLogging
	ReconciledAuthManifest *state.ServiceReconciledAuthManifest
}
