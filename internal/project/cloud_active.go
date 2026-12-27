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

package project

import (
	"strings"

	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/state"
)

// CloudResourcesActive reports whether the project still has deployed cloud resources
// beyond bootstrap IAM (services, network, project shell, etc.).
func CloudResourcesActive(merged types.Project, stateProj state.Project) bool {
	if len(LiveComponents(merged)) > 0 {
		return true
	}
	if stateProj.Network.Deployed() {
		return true
	}
	return shellResourcesActive(stateProj)
}

func shellResourcesActive(stateProj state.Project) bool {
	awsState := stateProj.Provider.AWS
	if awsState == nil {
		return false
	}
	if strings.TrimSpace(awsState.Storage.BucketName) != "" {
		return true
	}
	if awsState.ModelWorkerInfra.Configured() || awsState.ImageBuildWorkerInfra.Configured() {
		return true
	}
	return false
}
