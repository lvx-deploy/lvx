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

package planpreview

import "lvx-deploy/internal/types/plan"

type credentialsDockerHubBlock struct {
	DockerHub plan.DockerHubCredentials `yaml:"docker_hub"`
}

type credentialsHuggingFaceBlock struct {
	HuggingFace plan.HuggingFaceCredentials `yaml:"hugging_face"`
}

// CredentialsDockerHubPlanSnippet is the credentials.docker_hub slice for CLI diffs.
type CredentialsDockerHubPlanSnippet struct {
	Credentials credentialsDockerHubBlock `yaml:"credentials"`
}

// CredentialsHuggingFacePlanSnippet is the credentials.hugging_face slice for CLI diffs.
type CredentialsHuggingFacePlanSnippet struct {
	Credentials credentialsHuggingFaceBlock `yaml:"credentials"`
}

// CredentialsDockerHubEntry returns a docker_hub-only credentials snippet for diff output.
func CredentialsDockerHubEntry(d plan.DockerHubCredentials) CredentialsDockerHubPlanSnippet {
	return CredentialsDockerHubPlanSnippet{
		Credentials: credentialsDockerHubBlock{DockerHub: d},
	}
}

// CredentialsHuggingFaceEntry returns a hugging_face-only credentials snippet for diff output.
func CredentialsHuggingFaceEntry(h plan.HuggingFaceCredentials) CredentialsHuggingFacePlanSnippet {
	return CredentialsHuggingFacePlanSnippet{
		Credentials: credentialsHuggingFaceBlock{HuggingFace: h},
	}
}
