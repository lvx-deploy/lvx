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

package e2e

import (
	"context"
	"fmt"
	"strings"

	"lvx-deploy/internal/repository"
)

// runWorkloadServiceDeploy watches one already-reviewed service graph. The
// scenario must establish project ownership, quota, budget and cleanup first.
func runWorkloadServiceDeploy(ctx context.Context, h *TestHelper, repo *repository.ProjectRepository, runner liveProcessRunner, scope liveInventoryScope, scenario concurrentServicesScenario, exerciseDetach bool, shared *sharedWorkloadProject, point *campaignActive) (concurrentServiceIdentity, error) {
	if len(scenario.Services) != 1 {
		return concurrentServiceIdentity{}, fmt.Errorf("workload requires exactly one service")
	}
	var detached *concurrentServiceIdentity
	if shared != nil && shared.active != nil {
		p, s, err := shared.read()
		if err != nil || verifyWatchSession(p, s, shared.active) != nil {
			return concurrentServiceIdentity{}, fmt.Errorf("service journal changed")
		}
		id, err := shared.currentService(ctx, scenario, true)
		if err != nil {
			return concurrentServiceIdentity{}, err
		}
		detached = &id
	} else if exerciseDetach {
		first := h.RunLiveContextDetachAfter(ctx, []string{"Starting service…"}, "deploy", "--yes", "--wait-services")
		if first.ExitCode != 0 || !strings.Contains(first.Output, "Continuing without waiting for service startup") || strings.Contains(first.Output, "Deployment complete") {
			return concurrentServiceIdentity{}, fmt.Errorf("service detach did not meet the watch assertions")
		}
		checkpoint, err := repo.ReadState()
		if err != nil {
			return concurrentServiceIdentity{}, fmt.Errorf("read detached service state")
		}
		identities, err := concurrentServiceIdentities(checkpoint, scenario, false)
		if err != nil || len(identities) != 1 {
			return concurrentServiceIdentity{}, fmt.Errorf("detached service did not retain its deployment identity")
		}
		identities, err = waitForConcurrentServiceInstances(ctx, runner, scope, identities)
		if err != nil || len(identities[0].InstanceIDs) != 1 {
			return concurrentServiceIdentity{}, fmt.Errorf("detached service did not retain exactly one instance")
		}
		detached = &identities[0]
		if shared != nil && !shared.disableActive {
			point.ServiceHash = activeDigest(*detached)
			if err := shared.saveActive(saveServiceWatch, point); err != nil {
				return concurrentServiceIdentity{}, err
			}
		}
	}
	result := h.RunLiveContextAttached(ctx, "deploy", "--yes", "--wait-services")
	if result.ExitCode != 0 {
		if shared != nil && shared.holdActive && campaignSSOFailure(result) {
			return concurrentServiceIdentity{}, errActiveExpired
		}
		return concurrentServiceIdentity{}, fmt.Errorf("service deployment failed with exit code %d", result.ExitCode)
	}
	if exerciseDetach && (!strings.Contains(result.Output, "Resuming In-flight Deployment Watch") || strings.Contains(result.Output, "Are you sure you want to proceed with deploying these changes?")) {
		return concurrentServiceIdentity{}, fmt.Errorf("service deployment did not resume the existing rollout")
	}
	settled, err := repo.ReadState()
	if err != nil {
		return concurrentServiceIdentity{}, fmt.Errorf("read settled service state")
	}
	identities, err := concurrentServiceIdentities(settled, scenario, true)
	if err != nil || len(identities) != 1 {
		return concurrentServiceIdentity{}, fmt.Errorf("service did not settle with an active endpoint and key")
	}
	identities, err = waitForConcurrentServiceInstances(ctx, runner, scope, identities)
	if err != nil || len(identities[0].InstanceIDs) != 1 {
		return concurrentServiceIdentity{}, fmt.Errorf("service did not settle with one instance")
	}
	identity := identities[0]
	if detached != nil && (identity.ASGName != detached.ASGName || identity.TargetGroupARN != detached.TargetGroupARN || identity.InstanceIDs[0] != detached.InstanceIDs[0]) {
		return concurrentServiceIdentity{}, fmt.Errorf("service identity changed during resume")
	}
	return identity, nil
}
