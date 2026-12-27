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

// Project is the root type serialized to/from lvx-state.yaml.
type Project struct {
	Name string `json:"name" yaml:"name"`
	ID   string `json:"id" yaml:"id"`
	Desc string `json:"description,omitempty" yaml:"description,omitempty"`

	Provider ProjectProvider `json:"provider" yaml:"provider"`
	Network  Network         `json:"network" yaml:"network"`

	Models    []Model    `json:"models" yaml:"models"`
	Images    []Image    `json:"images" yaml:"images"`
	Services  []Service  `json:"services" yaml:"services"`
	Endpoints []Endpoint `json:"endpoints" yaml:"endpoints"`
	Keys      []Key      `json:"keys" yaml:"keys"`

	ActiveDeployment *ActiveDeployment  `json:"active_deployment,omitempty" yaml:"active_deployment,omitempty"`
	Meta             common.ProjectMeta `json:"meta" yaml:"meta"`
}

// ActiveDeployment records the original start and scope while work can still continue.
// StartedAt is absent for a deployment discovered in flight after upgrading.
type ActiveDeployment struct {
	StartedAt time.Time             `json:"started_at,omitempty" yaml:"started_at,omitempty"`
	Scope     []DeploymentOperation `json:"scope" yaml:"scope"`
}

type DeploymentOperation struct {
	Kind   common.ComponentKind `json:"kind" yaml:"kind"`
	ID     string               `json:"id" yaml:"id"`
	Action string               `json:"action" yaml:"action"`
}

type ProjectProvider struct {
	AWS *ProviderAWS `json:"aws,omitempty" yaml:"aws,omitempty"`
}

type ProviderAWS struct {
	Region    string `json:"region" yaml:"region"`
	AccountID string `json:"account_id" yaml:"account_id"`

	// Cloud bootstrap IAM binding (lvx project bootstrap).
	BootstrapStackName        string   `json:"bootstrap_stack_name,omitempty" yaml:"bootstrap_stack_name,omitempty"`
	BootstrapTemplateVersion  string   `json:"bootstrap_template_version,omitempty" yaml:"bootstrap_template_version,omitempty"`
	AutomationRoleARN         string   `json:"automation_role_arn,omitempty" yaml:"automation_role_arn,omitempty"`
	OperatorRoleARNs          []string `json:"operator_role_arns,omitempty" yaml:"operator_role_arns,omitempty"`
	SessionRoleARN            string   `json:"session_role_arn,omitempty" yaml:"session_role_arn,omitempty"`
	SessionInstanceProfileARN string   `json:"session_instance_profile_arn,omitempty" yaml:"session_instance_profile_arn,omitempty"`

	Secrets        ProviderSecrets `json:"secrets" yaml:"secrets"`
	Storage        Storage         `json:"storage" yaml:"storage"`
	TempEC2Workers StagingWorkers  `json:"temp_ec2_workers,omitempty" yaml:"temp_ec2_workers,omitempty"`

	ModelWorkerInfra      WorkerInfra `json:"model_worker_infra" yaml:"model_worker_infra"`
	ImageBuildWorkerInfra WorkerInfra `json:"image_build_worker_infra" yaml:"image_build_worker_infra"`
}

type ProviderSecrets struct {
	DockerHub   DockerHubSecret   `json:"docker_hub,omitempty" yaml:"docker_hub,omitempty"`
	HuggingFace HuggingFaceSecret `json:"hugging_face,omitempty" yaml:"hugging_face,omitempty"`
}

type DockerHubSecret struct {
	CredentialsSecretARN string               `json:"credentials_secret_arn" yaml:"credentials_secret_arn"`
	Meta                 common.ComponentMeta `json:"meta,omitempty" yaml:"meta,omitempty"`
}

type HuggingFaceSecret struct {
	CredentialsSecretARN string               `json:"credentials_secret_arn" yaml:"credentials_secret_arn"`
	Meta                 common.ComponentMeta `json:"meta,omitempty" yaml:"meta,omitempty"`
}

type Storage struct {
	BucketName    string               `json:"bucket_name" yaml:"bucket_name"`
	DeployJournal *AWSDeployJournal    `json:"deploy_journal,omitempty" yaml:"deploy_journal,omitempty"`
	Meta          common.ComponentMeta `json:"meta,omitempty" yaml:"meta,omitempty"`
}

type StagingWorkers struct {
	ModelStaging common.StagingQueue `json:"model_staging,omitempty" yaml:"model_staging,omitempty"`
}

// DockerHubSecretEmpty reports whether no Docker Hub secret is recorded in state.
func DockerHubSecretEmpty(s DockerHubSecret) bool {
	return s.CredentialsSecretARN == "" && ComponentMetaEmpty(s.Meta)
}

// HuggingFaceSecretEmpty reports whether no Hugging Face secret is recorded in state.
func HuggingFaceSecretEmpty(s HuggingFaceSecret) bool {
	return s.CredentialsSecretARN == "" && ComponentMetaEmpty(s.Meta)
}

type WorkerInfra struct {
	IAMRoleName         string `json:"iam_role_name,omitempty" yaml:"iam_role_name,omitempty"`
	InstanceProfileName string `json:"instance_profile_name,omitempty" yaml:"instance_profile_name,omitempty"`
	SGID                string `json:"security_group_id,omitempty" yaml:"security_group_id,omitempty"`
	WorkerLaunchCount   int    `json:"worker_launch_count,omitempty" yaml:"worker_launch_count,omitempty"`
}

// Configured reports whether worker infra resources are recorded in state.
func (w WorkerInfra) Configured() bool {
	return w.IAMRoleName != "" || w.InstanceProfileName != "" || w.SGID != ""
}
