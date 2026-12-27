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

package service

import (
	"context"
	"fmt"

	deploymeta "lvx-deploy/internal/deploy/deployment"
)

// AuditDeleteService scans live AWS state to determine which delete steps are
// already satisfied (resource already absent). Called before the delete step loop.
func (d *Deployer) AuditDeleteService(ctx context.Context, deployment *deploymeta.ServiceDeployment) (*ServiceAuditResult, error) {
	d.hydrateServiceStateFromDeployment(deployment)

	if err := d.discoverServiceResources(ctx); err != nil {
		return nil, fmt.Errorf("failed to discover service resources by tags: %w", err)
	}
	if err := d.reconcileServiceStateAgainstAWS(ctx); err != nil {
		return nil, err
	}

	observed := observedFromServiceDeploymentState(d.state)

	// Delete-step readiness uses !isPresentX: absent resources are skipped, present ones run.
	return &ServiceAuditResult{
		Observed:      observed,
		StepReadiness: buildServiceStepReadiness(observed),
	}, nil
}
