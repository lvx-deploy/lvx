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

import "lvx-deploy/internal/types"

// clearServiceStateAfterDeleteStep drops in-memory handles for resources removed
// (or already absent) during service delete.
func (d *Deployer) clearServiceStateAfterDeleteStep(stepKey string) {
	switch stepKey {
	case types.StepAWSServiceDeleteASG:
		d.state.AutoScalingGroupName = ""
		d.state.ASGCapacityKnown = false
	case types.StepAWSServiceDeleteLT:
		d.clearLaunchTemplateState()
	case types.StepAWSServiceBootstrapListenerRuleDelete:
		d.state.BootstrapListenerRuleARN = ""
		d.state.BootstrapListenerRulePath = ""
	case types.StepAWSServiceDeleteTG:
		d.state.TargetGroupARN = ""
	case types.StepAWSServiceDeleteSG:
		d.state.SecurityGroupID = ""
	case types.StepAWSServiceDeleteIAM:
		d.state.IAMRoleARN = ""
	case types.StepAWSServiceAuthManifestDelete:
		d.state.AuthManifestPresent = false
	case types.StepAWSServiceLogsDelete:
		d.state.LogGroupName = ""
		d.state.UsageLogGroupName = ""
		d.state.UsageLogRetentionDays = 0
	}
}
