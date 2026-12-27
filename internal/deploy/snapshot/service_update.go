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

package snapshot

import (
	"lvx-deploy/internal/servicescaling"
	"lvx-deploy/internal/types"
	plantypes "lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

func ServiceUpdatePending(key string, svc *types.Service, project *types.Project) bool {
	if svc == nil {
		return true
	}
	journal := svc.State.DeployJournal
	asgPending, policyPending := servicescaling.ReconcilePending(svc.State.ReconciledScaling, svc.Plan.Scaling, true)

	switch key {
	case types.StepAWSServiceIAMCreate,
		types.StepAWSServiceLogsCreate,
		types.StepAWSServiceSGCreate,
		types.StepAWSServiceTGCreate,
		types.StepAWSServiceCreateLT:
		if svc.State.Status == state.ServiceStatusActive {
			return false
		}
		return !serviceStepDone(key, svc, journal, project)
	case types.StepAWSServiceUsageLogsReconcile:
		if !plantypes.EffectiveServiceLogging(svc.Plan.Logging).Usage.IsEnabled() {
			return false
		}
		if svc.State.Status == state.ServiceStatusActive {
			return !svc.State.ReconciledLogging.Matches(svc.Plan.Logging)
		}
		return !serviceStepDone(key, svc, journal, project)
	case types.StepAWSServiceCreateASG:
		if !serviceStepDone(key, svc, journal, project) {
			return true
		}
		return asgPending
	case types.StepAWSServiceCreateASGScalingPolicy:
		if !serviceStepDone(key, svc, journal, project) && servicescaling.Norm(svc.Plan.Scaling).Elastic {
			return true
		}
		return policyPending
	case types.StepAWSServiceBootstrapListenerRuleCreate:
		if serviceBootstrapListenerSettled(svc, project, journal) {
			return false
		}
		return !serviceUpdateSkipsBootstrapWait(svc, project, asgPending, policyPending)
	case types.StepAWSServiceWaitInstance, types.StepAWSServiceWaitReady:
		return !serviceUpdateSkipsBootstrapWait(svc, project, asgPending, policyPending)
	default:
		return !serviceStepDone(key, svc, journal, project)
	}
}

func serviceBootstrapListenerSettled(svc *types.Service, project *types.Project, journal *state.AWSDeployJournal) bool {
	if serviceStepDone(types.StepAWSServiceBootstrapListenerRuleCreate, svc, journal, project) {
		return true
	}
	if svc.State.Status == state.ServiceStatusActive && serviceHasHTTPListenerRouting(project, svc.ID) {
		return true
	}
	return false
}

func serviceUpdateSkipsBootstrapWait(svc *types.Service, _ *types.Project, asgPending, policyPending bool) bool {
	if svc.State.Status != state.ServiceStatusActive {
		return false
	}
	return !servicescaling.UpdateNeedsBootstrapWait(svc.State.ReconciledScaling, svc.Plan.Scaling, asgPending, policyPending)
}
