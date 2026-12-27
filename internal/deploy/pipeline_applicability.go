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
	"fmt"

	"lvx-deploy/internal/deploy/pipeline"
)

// phaseApplicable binds the contract's conditions to the current session.
func (o *Orchestrator) phaseApplicable(condition pipeline.Condition, afterDeletes, afterDeploy bool) (bool, error) {
	switch condition {
	case pipeline.Always:
		return true, nil
	case pipeline.FoundationWork:
		return o.ExecutionPlan.HasNetworkFoundationWork(), nil
	case pipeline.EdgeRecreate:
		return o.ExecutionPlan.HasNetworkEdgeDelete() && o.ExecutionPlan.HasNetworkEdgeCreate(), nil
	case pipeline.StorageNeeded:
		return o.ExecutionPlan.NeedsProjectStorage(), nil
	case pipeline.CredentialsNeeded:
		return o.ExecutionPlan.NeedsCredentialsDeploy(), nil
	case pipeline.ModelStagingNeeded:
		return o.ExecutionPlan.NeedsModelStaging(), nil
	case pipeline.ImageBuildNeeded:
		return o.ExecutionPlan.NeedsImageBuild(), nil
	case pipeline.EdgeApplyNeeded:
		return o.ExecutionPlan.HasNetworkEdgeCreate(), nil
	case pipeline.KeyDeletesNeeded:
		return o.hasKeysNeedingDelete(), nil
	case pipeline.EndpointDeletesNeeded:
		return o.hasEndpointsNeedingDelete(), nil
	case pipeline.PreServiceAuthNeeded:
		return o.needsPreServiceAuthManifestSync(afterDeletes), nil
	case pipeline.EndpointRewireNeeded:
		return o.hasEndpointsNeedingPreServiceRoutingDeploy(), nil
	case pipeline.ServiceWorkNeeded:
		diff := o.ExecutionPlan.Diff.Services
		return len(diff.ToCreate)+len(diff.ToUpdate)+len(diff.ToDestroy) > 0, nil
	case pipeline.ModelDeletesNeeded:
		return len(o.ExecutionPlan.Diff.Models.ToDestroy) > 0, nil
	case pipeline.ImageDeletesNeeded:
		return len(o.ExecutionPlan.Diff.Images.ToDestroy) > 0, nil
	case pipeline.EdgeDeleteNeeded:
		return o.ExecutionPlan.HasNetworkEdgeDelete() && !o.ExecutionPlan.HasNetworkEdgeCreate(), nil
	case pipeline.FoundationDeleteNeeded:
		return o.ExecutionPlan.HasNetworkDestroy(), nil
	case pipeline.EndpointApplyNeeded:
		return o.hasEndpointDeployPhaseWork(), nil
	case pipeline.KeyApplyNeeded:
		return o.hasKeysNeedingDeploy(), nil
	case pipeline.PostDeployAuthNeeded:
		return afterDeploy || o.authManifestsNeedReconciliation(), nil
	case pipeline.ProjectDeleteNeeded:
		return o.ExecutionPlan.HasProjectShellDelete(), nil
	case pipeline.LocalPurgeNeeded:
		return !o.KeepLocal && o.ExecutionPlan != nil && o.ExecutionPlan.HasProjectShellDelete(), nil
	default:
		return false, fmt.Errorf("unbound deployment condition %q", condition)
	}
}
