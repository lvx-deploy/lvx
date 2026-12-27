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
	"context"
	"fmt"

	"lvx-deploy/internal/planner"
	"lvx-deploy/internal/repository"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
)

// AuditNetworkFoundation runs the AWS foundation audit used to enrich deploy plans.
func AuditNetworkFoundation(ctx context.Context, o *Orchestrator) (*planner.NetworkFoundationAuditResult, error) {
	if o == nil || o.Project == nil || o.Project.Network == nil || !o.Project.Network.Plan.FoundationDesired() {
		return &planner.NetworkFoundationAuditResult{PublicRoutingReady: true}, nil
	}
	provider, ok := o.Providers[common.ProviderAWS]
	if !ok {
		return nil, fmt.Errorf("AWS provider not initialized for network foundation audit")
	}
	networkProvider, err := requireCapability[NetworkProvider](provider, "network foundation audit")
	if err != nil {
		return nil, err
	}
	network := o.Project.Network
	if o.StateProject != nil {
		snapshot := types.Network{State: repository.RuntimeNetworkState(o.StateProject.Network)}
		network.State = networkProviderSnapshot(snapshot).State
	}
	deployer := networkProvider.NetworkDeployer(networkProviderSnapshot(*network))
	if deployer == nil {
		return nil, fmt.Errorf("provider returned no network deployer")
	}
	repairNeeded, err := deployer.FoundationRepairNeeded(ctx)
	if err != nil {
		return nil, err
	}
	return &planner.NetworkFoundationAuditResult{
		RepairNeeded:       repairNeeded,
		PublicRoutingReady: !repairNeeded,
	}, nil
}
