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

// Project is the root type serialized to/from lvx-plan.yaml.
type Project struct {
	Name     string        `json:"name" yaml:"name"`
	ID       string        `json:"id" yaml:"id"`
	OnDeploy common.Action `json:"on_deploy,omitempty" yaml:"on_deploy,omitempty"`
	Desc     string        `json:"description,omitempty" yaml:"description,omitempty"`

	Provider    Provider    `json:"provider" yaml:"provider"`
	Network     Network     `json:"network" yaml:"network"`
	Credentials Credentials `json:"credentials" yaml:"credentials"`

	Models    []Model    `json:"models" yaml:"models"`
	Images    []Image    `json:"images" yaml:"images"`
	Services  []Service  `json:"services" yaml:"services"`
	Endpoints []Endpoint `json:"endpoints" yaml:"endpoints"`
	Keys      []Key      `json:"keys" yaml:"keys"`

	Meta common.ProjectMeta `json:"meta" yaml:"meta"`
}

type Provider struct {
	AWS *ProviderAWS `json:"aws,omitempty" yaml:"aws,omitempty"`
}

type ProviderAWS struct {
	Region        string   `json:"region" yaml:"region"`
	Profile       string   `json:"profile,omitempty" yaml:"profile,omitempty"`
	OperatorRoles []string `json:"operator_roles,omitempty" yaml:"operator_roles,omitempty"`
}

type Credentials struct {
	DockerHub   DockerHubCredentials   `json:"docker_hub" yaml:"docker_hub"`
	HuggingFace HuggingFaceCredentials `json:"hugging_face" yaml:"hugging_face"`
}
