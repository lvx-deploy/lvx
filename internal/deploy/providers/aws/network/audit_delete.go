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

package network

import (
	"context"
	"fmt"

	"lvx-deploy/internal/deploy/deployment"
	"lvx-deploy/internal/types/common"
)

func (d *Deployer) AuditDeleteNetwork(ctx context.Context, deployment *deployment.NetworkDeployment) (*AuditResult, error) {
	d.hydrateStateFromDeployment(deployment)
	d.hydrateSubnetIDsFromNetworkState()
	if err := d.discoverAndMergeManagedResources(ctx); err != nil {
		return nil, fmt.Errorf("failed to discover network resources by tags: %w", err)
	}

	foundationDeleting := d.network.Plan.Foundation.OnDeploy == common.ActionDelete
	if foundationDeleting {
		if err := d.discoverManagedInternetGateways(ctx); err != nil {
			return nil, fmt.Errorf("failed to discover managed internet gateways: %w", err)
		}
		if err := d.discoverManagedSecurityGroupsInVPC(ctx); err != nil {
			return nil, fmt.Errorf("failed to discover managed security groups in VPC: %w", err)
		}
	}

	observed := observedFromDeploymentState(d.state)
	projectID := ""
	if d.provider != nil {
		projectID = d.provider.ProjectID()
	}

	region := d.provider.Region()

	return &AuditResult{
		Expected: ExpectedTopology{
			ProjectID: projectID,
			Region:    region,
		},
		Observed:      observed,
		StepReadiness: buildStepReadiness(ExpectedTopology{}, observed, foundationDeleting),
	}, nil
}
