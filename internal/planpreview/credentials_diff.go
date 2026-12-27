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

import (
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/plan"
)

// CredentialsDockerHubDiffPair returns before/after credential snippets for CLI diffs.
// Deploy intent (on_deploy) is omitted; delete shows docker_hub cleared in the plan file.
func CredentialsDockerHubDiffPair(before, after plan.DockerHubCredentials) (any, any) {
	b := before
	b.OnDeploy = ""
	a := after
	a.OnDeploy = ""
	if after.OnDeploy == common.ActionDelete || !after.Configured() {
		a = plan.EmptyDockerHubCredentials()
	}
	return CredentialsDockerHubEntry(b), CredentialsDockerHubEntry(a)
}

// CredentialsHuggingFaceDiffPair returns before/after credential snippets for CLI diffs.
func CredentialsHuggingFaceDiffPair(before, after plan.HuggingFaceCredentials) (any, any) {
	b := before
	b.OnDeploy = ""
	a := after
	a.OnDeploy = ""
	if after.OnDeploy == common.ActionDelete || !after.Configured() {
		a = plan.EmptyHuggingFaceCredentials()
	}
	return CredentialsHuggingFaceEntry(b), CredentialsHuggingFaceEntry(a)
}
