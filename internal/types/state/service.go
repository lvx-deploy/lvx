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

type Service struct {
	Component `yaml:",inline" json:",inline"`

	Status ServiceStatus `json:"status" yaml:"status"`

	AWS *ServiceAWS `json:"aws,omitempty" yaml:"aws,omitempty"`
}

type ServiceStatus string

const (
	ServiceStatusActive    ServiceStatus = "ACTIVE"
	ServiceStatusError     ServiceStatus = "ERROR"
	ServiceStatusDeploying ServiceStatus = "DEPLOYING"
	ServiceStatusDeleting  ServiceStatus = "DELETING"
)

// ServiceAWS holds AWS-specific service state. Infra resource handles live in
// DeployJournal.Resources; there are no parallel top-level ARN/ID fields.
type ServiceAWS struct {
	DeployJournal          *AWSDeployJournal              `json:"deploy_journal,omitempty" yaml:"deploy_journal,omitempty"`
	ReconciledScaling      *ServiceReconciledScaling      `json:"reconciled_scaling,omitempty" yaml:"reconciled_scaling,omitempty"`
	ReconciledLogging      *ServiceReconciledLogging      `json:"reconciled_logging,omitempty" yaml:"reconciled_logging,omitempty"`
	ReconciledAuthManifest *ServiceReconciledAuthManifest `json:"reconciled_auth_manifest,omitempty" yaml:"reconciled_auth_manifest,omitempty"`
}
