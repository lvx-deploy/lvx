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

package preflight

import (
	"strings"

	"lvx-deploy/internal/cloudbootstrap"
	"lvx-deploy/internal/deploy"
	"lvx-deploy/internal/ec2quota"
	"lvx-deploy/internal/planner"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

func buildPreflightContext(planPrj plan.Project, statePrj state.Project, binding cloudbootstrap.BootstrapBinding, operatorPrincipalARN string, planOperatorRoles []string) (preflightContext, error) {
	orchestrator, err := deploy.NewOrchestrator(&planPrj, &statePrj)
	if err != nil {
		return preflightContext{}, err
	}

	execPlan, err := orchestrator.BuildExecutionPlan(planner.ExecutionPlanOptions{
		Mode: planner.PlanModeLocal,
	})
	if err != nil {
		return preflightContext{}, err
	}

	pc := preflightContext{
		ProjectID:            planPrj.ID,
		Binding:              binding,
		OperatorPrincipalARN: operatorPrincipalARN,
		PlanOperatorRoles:    planOperatorRoles,
		HasPendingDeployWork: execPlan.HasPendingWork(),
		NeedsModelStaging:    execPlan.NeedsModelStaging(),
		HasServiceDeployWork: execPlan.HasServiceDeployWork(),
	}
	if planPrj.Credentials.DockerHub.Configured() {
		pc.DockerHubUsername = planPrj.Credentials.DockerHub.Username
	}
	if planPrj.Credentials.HuggingFace.Configured() ||
		(statePrj.Provider.AWS != nil && statePrj.Provider.AWS.Secrets.HuggingFace.CredentialsSecretARN != "") {
		pc.HuggingFaceConfigured = true
	}
	if statePrj.Provider.AWS != nil {
		pc.DockerHubSecretARN = statePrj.Provider.AWS.Secrets.DockerHub.CredentialsSecretARN
		pc.HuggingFaceSecretARN = statePrj.Provider.AWS.Secrets.HuggingFace.CredentialsSecretARN
	}
	pc.StagingSubnetID = stagingSubnetFromState(statePrj)
	if execPlan.Diff != nil {
		pc.ImagesToBuild = execPlan.Diff.Images.ToBuild
		pc.DockerHubCredentialAction = execPlan.Diff.Credentials.DockerHubSecret
		pc.HuggingFaceCredentialAction = execPlan.Diff.Credentials.HuggingFaceSecret
	}
	region := strings.TrimSpace(planPrj.Provider.AWS.Region)
	pc.Region = region
	pc.StagingProject = orchestrator.Project
	pc.QuotaDemand, pc.NeedsEC2CapacityCheck = ec2quota.DemandFromExecutionPlan(execPlan, orchestrator.Project, region)
	return pc, nil
}

func needsDockerHubCredentialCheck(pc preflightContext) bool {
	if len(pc.ImagesToBuild) > 0 {
		return true
	}
	switch pc.DockerHubCredentialAction {
	case common.ActionCreate, common.ActionUpdate:
		return true
	default:
		return false
	}
}

func needsHuggingFaceCredentialCheck(pc preflightContext) bool {
	if pc.HuggingFaceConfigured && pc.NeedsModelStaging {
		return true
	}
	return pc.HuggingFaceCredentialAction == common.ActionCreate ||
		pc.HuggingFaceCredentialAction == common.ActionUpdate
}
