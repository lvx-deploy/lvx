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
	"lvx-deploy/internal/types/state"
)

// buildServiceStepReadiness returns a map of step key → whether the step is
// already satisfied by live AWS state (true = skip, false = run).
//
// Deploy steps: ready when the resource already exists (and for ASG, when
// capacity matches the plan). Delete steps: ready when the resource is already gone.
func buildServiceStepReadiness(observed ObservedServiceState) map[string]bool {
	return buildServiceStepReadinessForPath(observed, scalingCapacityPlan{})
}

func buildServiceStepReadinessForPath(observed ObservedServiceState, plan scalingCapacityPlan) map[string]bool {
	readiness := map[string]bool{
		types.StepAWSServiceDeployStart: true,
		types.StepAWSServiceDeleteStart: true,

		types.StepAWSServiceIAMCreate:          iamCreateReady(observed),
		types.StepAWSServiceLogsCreate:         isPresentName(observed.LogGroup),
		types.StepAWSServiceUsageLogsReconcile: observed.UsageLogsOK,
		types.StepAWSServiceSGCreate:           sgCreateReady(observed),
		types.StepAWSServiceTGCreate:           tgCreateReady(observed),
		// A recreated target group has a new ARN, which must reach new instances.
		types.StepAWSServiceCreateLT:                    launchTemplateReady(observed) && tgCreateReady(observed),
		types.StepAWSServiceCreateASG:                   asgCreateReady(observed, plan),
		types.StepAWSServiceCreateASGScalingPolicy:      asgScalingPolicyReady(observed, plan),
		types.StepAWSServiceBootstrapListenerRuleCreate: isPresentARN(observed.BootstrapListenerRule),
		types.StepAWSServiceWaitInstance:                false,
		types.StepAWSServiceWaitReady:                   false,

		types.StepAWSServiceDeleteASG:                   !isPresentName(observed.ASG),
		types.StepAWSServiceDeleteLT:                    !isPresentID(observed.LaunchTemplate),
		types.StepAWSServiceBootstrapListenerRuleDelete: !isPresentARN(observed.BootstrapListenerRule),
		types.StepAWSServiceDeleteTG:                    !isPresentARN(observed.TargetGroup),
		types.StepAWSServiceDeleteSG:                    !isPresentID(observed.SecurityGroup),
		types.StepAWSServiceDeleteIAM:                   !isPresentARN(observed.IAMRole),
		types.StepAWSServiceAuthManifestDelete:          !observed.AuthManifestPresent,
		// This idempotent cleanup must run even when recovering a compacted journal.
		types.StepAWSServiceScalingTelemetryDelete: false,
		types.StepAWSServiceLogsDelete:             !isPresentName(observed.LogGroup) && !isPresentName(observed.UsageLogGroup),
	}

	readiness[types.StepAWSServiceDeployComplete] = allReady(readiness, types.ServiceSteps.ExecutableKeys(types.StepSequenceDeploy))

	readiness[types.StepAWSServiceDeleteComplete] = allReady(readiness, types.ServiceSteps.ExecutableKeys(types.StepSequenceDelete))

	return readiness
}

// iamCreateReady reports whether IAM create can be skipped.
// Ready when the role exists, the auth-access inline policy is present, and the
// logs inline policy covers the usage log group.
func iamCreateReady(observed ObservedServiceState) bool {
	return isPresentARN(observed.IAMRole) && observed.AuthPolicyPresent && observed.LogsPolicyUsageOK
}

// tgCreateReady reports whether TG create can be skipped.
// Ready when the TG exists and its port matches the desired lvx-auth listen port.
func tgCreateReady(observed ObservedServiceState) bool {
	return isPresentARN(observed.TargetGroup) && observed.TargetGroupPortOK
}

// sgCreateReady reports whether SG create can be skipped.
// Ready when the SG exists and allows ALB traffic on the listen port.
func sgCreateReady(observed ObservedServiceState) bool {
	return isPresentID(observed.SecurityGroup) && observed.SGHasListenPortIngress
}

// launchTemplateReady reports whether create_lt can be skipped.
// Ready when the LT exists, its $Latest root volume is large enough for the
// built AMI snapshot, and userdata already configures CloudWatch, docker start,
// and lvx-auth sidecar boot.
func launchTemplateReady(observed ObservedServiceState) bool {
	if !isPresentID(observed.LaunchTemplate) {
		return false
	}
	if !observed.LTRootVolumeKnown {
		return false
	}
	if observed.LTRootVolumeGiB < serviceRootVolumeGiB() {
		return false
	}
	return observed.LTHasCloudWatchConfig &&
		observed.LTHasServiceBootCommand &&
		observed.LTHasAuthEnvConfig
}

func allReady(readiness map[string]bool, keys []string) bool {
	for _, key := range keys {
		if !readiness[key] {
			return false
		}
	}
	return true
}

func isPresentID(res state.AWSDeployResource) bool {
	return res.ID != ""
}

func isPresentARN(res state.AWSDeployResource) bool {
	return res.ARN != ""
}

func isPresentName(res state.AWSDeployResource) bool {
	return res.Name != ""
}

// applyBootstrapFinalizeReadiness marks bootstrap wait steps satisfied after the
// orchestrator's ELB health watch - finalize should journal success, not re-wait.
func applyBootstrapFinalizeReadiness(readiness map[string]bool) {
	if readiness == nil {
		return
	}
	readiness[types.StepAWSServiceWaitInstance] = true
	readiness[types.StepAWSServiceWaitReady] = true
	readiness[types.StepAWSServiceDeployComplete] = allReady(readiness, types.ServiceSteps.ExecutableKeys(types.StepSequenceDeploy))
}
