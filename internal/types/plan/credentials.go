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

package plan

import "lvx-deploy/internal/types/common"

const (
	EnvVarDockerHubToken   = "DOCKER_HUB_TOKEN"
	EnvVarHuggingFaceToken = "HUGGING_FACE_TOKEN"
)

type DockerHubCredentials struct {
	OnDeploy common.Action `json:"on_deploy,omitempty" yaml:"on_deploy,omitempty"`
	Username string        `json:"username,omitempty" yaml:"username,omitempty"`
}

// Configured reports whether Docker Hub credentials are set in the plan.
func (c DockerHubCredentials) Configured() bool {
	return c.Username != ""
}

type HuggingFaceCredentials struct {
	OnDeploy common.Action `json:"on_deploy,omitempty" yaml:"on_deploy,omitempty"`
	Enabled  bool          `json:"enabled,omitempty" yaml:"enabled,omitempty"`
}

// Configured reports whether Hugging Face authentication is set in the plan.
func (c HuggingFaceCredentials) Configured() bool {
	return c.Enabled
}

// DefaultCredentials returns the initial credentials block for a new project.
func DefaultCredentials() Credentials {
	return Credentials{
		DockerHub:   EmptyDockerHubCredentials(),
		HuggingFace: EmptyHuggingFaceCredentials(),
	}
}

// EmptyDockerHubCredentials returns an unconfigured Docker Hub credentials block.
func EmptyDockerHubCredentials() DockerHubCredentials {
	return DockerHubCredentials{}
}

// EmptyHuggingFaceCredentials returns an unconfigured Hugging Face credentials block.
func EmptyHuggingFaceCredentials() HuggingFaceCredentials {
	return HuggingFaceCredentials{}
}
