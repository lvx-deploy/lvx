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

package credentials

import (
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

// AddHuggingFace enables Hugging Face authentication in the plan.
func AddHuggingFace(planProj plan.Project) (plan.Project, AddResult) {
	if planProj.Credentials.HuggingFace.Configured() && planProj.Credentials.HuggingFace.OnDeploy != common.ActionDelete {
		return planProj, AddResult{Outcome: AddOutcomeAlreadyConfigured}
	}
	planProj.Credentials.HuggingFace = plan.HuggingFaceCredentials{
		OnDeploy: common.ActionCreate,
		Enabled:  true,
	}
	return planProj, AddResult{Outcome: AddOutcomeCreated}
}

// DeleteHuggingFace removes or marks Hugging Face credentials for deletion.
func DeleteHuggingFace(planProj plan.Project, stateProj state.Project) (plan.Project, DeleteResult) {
	arn := HuggingFaceSecretARN(stateProj)
	if !planProj.Credentials.HuggingFace.Configured() && arn == "" {
		return planProj, DeleteResult{Outcome: DeleteOutcomeNotConfigured}
	}
	// Keep the credential configured while its explicit deletion is pending.
	planProj.Credentials.HuggingFace.Enabled = true
	if planProj.Credentials.HuggingFace.OnDeploy == common.ActionDelete {
		return planProj, DeleteResult{Outcome: DeleteOutcomeAlreadyPlanned}
	}

	if arn != "" {
		planProj.Credentials.HuggingFace.OnDeploy = common.ActionDelete
		return planProj, DeleteResult{Outcome: DeleteOutcomePlannedDelete}
	}
	planProj.Credentials.HuggingFace = plan.EmptyHuggingFaceCredentials()
	return planProj, DeleteResult{Outcome: DeleteOutcomeRemovedFromPlan}
}

// RestoreHuggingFace clears on_deploy DELETE on Hugging Face credentials.
func RestoreHuggingFace(planProj plan.Project) (plan.Project, bool) {
	if !planProj.Credentials.HuggingFace.Configured() {
		return planProj, false
	}
	if planProj.Credentials.HuggingFace.OnDeploy != common.ActionDelete {
		return planProj, false
	}
	planProj.Credentials.HuggingFace.Enabled = true
	planProj.Credentials.HuggingFace.OnDeploy = ""
	return planProj, true
}
