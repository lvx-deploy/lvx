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
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/state"
)

// provisionRequiresBootstrap reports whether the orchestrator should run the
// bootstrap phase (wait_instance / ELB health watch) after provision-only deploy.
func (d *Deployer) provisionRequiresBootstrap(audit *ServiceAuditResult, executed map[string]bool) bool {
	// Scaling to zero never needs an instance or inference-health wait. Evaluate
	// the deploy-normalized target before status/action gates so a retry from
	// ERROR can settle at zero as well. For a brand-new service whose plan omits
	// scaling, DeployNorm still resolves the initial 0/0 fields to the 1/1
	// default, so CREATE does not accidentally skip bootstrap.
	plan := d.scalingCapacityPlan()
	if plan.Max == 0 && plan.Min == 0 {
		return false
	}

	if d.service.State.Status != state.ServiceStatusActive {
		return true
	}
	if d.service.OnDeploy != common.ActionUpdate {
		return true
	}
	if executed == nil {
		return true
	}

	infraSteps := []string{
		types.StepAWSServiceIAMCreate,
		types.StepAWSServiceLogsCreate,
		types.StepAWSServiceSGCreate,
		types.StepAWSServiceTGCreate,
		types.StepAWSServiceCreateLT,
	}
	for _, key := range infraSteps {
		if executed[key] {
			return true
		}
	}

	if !executed[types.StepAWSServiceCreateASG] {
		return false
	}

	if audit == nil {
		return true
	}
	if plan.SetDesiredOnUpdate {
		return true
	}
	obs := audit.Observed
	if obs.ASGCapacityKnown && plan.Min > obs.ASGMinSize {
		return true
	}
	return false
}
