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

package deploy

import (
	"strings"

	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/state"
)

func clearVPCScopedWorkerState(aws *state.ProviderAWS) {
	clearWorkerInfraSecurityGroup(&aws.ModelWorkerInfra)
	clearWorkerInfraSecurityGroup(&aws.ImageBuildWorkerInfra)
	aws.TempEC2Workers = state.StagingWorkers{}
}

// invalidateVPCScopedWorkerState clears VPC-scoped worker resources while
// retaining account-level IAM handles.
func (o *Orchestrator) invalidateVPCScopedWorkerState() {
	if o.StateProject == nil || o.StateProject.Provider.AWS == nil {
		return
	}
	o.updateObservedAWS(clearVPCScopedWorkerState)
}

func clearWorkerInfraSecurityGroup(infra *state.WorkerInfra) {
	if infra == nil {
		return
	}
	infra.SGID = ""
}

func networkFoundationVPCID(network *types.Network) string {
	if network == nil || network.State.AWS == nil {
		return ""
	}
	return strings.TrimSpace(network.State.AWS.Foundation.VPC.ID)
}

func networkFoundationVPCChanged(prevVPC, nextVPC string) bool {
	prevVPC = strings.TrimSpace(prevVPC)
	nextVPC = strings.TrimSpace(nextVPC)
	if prevVPC == "" || nextVPC == "" {
		return false
	}
	return prevVPC != nextVPC
}
