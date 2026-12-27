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
	"testing"

	"lvx-deploy/internal/defaults"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/state"
)

func fixedPlan(min, max, desired int32) scalingCapacityPlan {
	return scalingCapacityPlan{
		Min:                min,
		Max:                max,
		Desired:            desired,
		SetDesiredOnUpdate: true,
		AutoscalingEnabled: false,
	}
}

func TestLaunchTemplateReconciledWhenTargetGroupNeedsRecreation(t *testing.T) {
	obs := ObservedServiceState{
		LaunchTemplate:    state.AWSDeployResource{ID: "lt-1"},
		LTRootVolumeKnown: true, LTRootVolumeGiB: serviceRootVolumeGiB(),
		LTHasCloudWatchConfig: true, LTHasServiceBootCommand: true, LTHasAuthEnvConfig: true,
	}
	if buildServiceStepReadiness(obs)[types.StepAWSServiceCreateLT] {
		t.Fatal("a new target group ARN requires updated launch template user data")
	}
	obs.TargetGroup = state.AWSDeployResource{ARN: "arn:target-group"}
	obs.TargetGroupPortOK = true
	if !buildServiceStepReadiness(obs)[types.StepAWSServiceCreateLT] {
		t.Fatal("a ready target group and launch template should not need reconciliation")
	}
}

func elasticPlan(min, max int32, target float64) scalingCapacityPlan {
	return scalingCapacityPlan{
		Min:                min,
		Max:                max,
		Desired:            min,
		SetDesiredOnUpdate: false,
		AutoscalingEnabled: true,
		ConcurrencyTarget:  target,
	}
}

func TestAsgCreateReady_MissingASG(t *testing.T) {
	if asgCreateReady(ObservedServiceState{}, fixedPlan(1, 1, 1)) {
		t.Fatal("expected not ready when ASG missing")
	}
}

func TestAsgCreateReady_CapacityMismatch(t *testing.T) {
	obs := ObservedServiceState{
		ASG:                state.AWSDeployResource{Name: "lvx-srv-1"},
		ASGCapacityKnown:   true,
		ASGMinSize:         1,
		ASGMaxSize:         1,
		ASGDesiredCapacity: 1,
	}
	if asgCreateReady(obs, fixedPlan(2, 4, 2)) {
		t.Fatal("expected not ready when capacity differs from plan")
	}
}

func TestAsgCreateReady_CapacityMatch(t *testing.T) {
	obs := ObservedServiceState{
		ASG:                       state.AWSDeployResource{Name: "lvx-srv-1"},
		ASGCapacityKnown:          true,
		ASGMinSize:                2,
		ASGMaxSize:                4,
		ASGDesiredCapacity:        2,
		ASGHealthCheckGracePeriod: asgHealthCheckGracePeriod,
	}
	if !asgCreateReady(obs, fixedPlan(2, 4, 2)) {
		t.Fatal("expected ready when capacity matches plan")
	}
}

func TestAsgCreateReady_ScaleToZeroRequiresLiveCapacityMatch(t *testing.T) {
	obs := ObservedServiceState{
		ASG:                       state.AWSDeployResource{Name: "lvx-srv-1"},
		ASGCapacityKnown:          true,
		ASGMinSize:                1,
		ASGMaxSize:                1,
		ASGDesiredCapacity:        1,
		ASGHealthCheckGracePeriod: asgHealthCheckGracePeriod,
	}
	if asgCreateReady(obs, fixedPlan(0, 0, 0)) {
		t.Fatal("expected scale-to-zero reconcile while live capacity remains non-zero")
	}

	obs.ASGMinSize = 0
	obs.ASGMaxSize = 0
	obs.ASGDesiredCapacity = 0
	if !asgCreateReady(obs, fixedPlan(0, 0, 0)) {
		t.Fatal("expected scale-to-zero ready after live capacity reaches zero")
	}
}

func TestAsgCreateReady_ElasticIgnoresDesiredDrift(t *testing.T) {
	obs := ObservedServiceState{
		ASG:                       state.AWSDeployResource{Name: "lvx-srv-1"},
		ASGCapacityKnown:          true,
		ASGMinSize:                1,
		ASGMaxSize:                5,
		ASGDesiredCapacity:        4,
		ASGHealthCheckGracePeriod: asgHealthCheckGracePeriod,
	}
	if !asgCreateReady(obs, elasticPlan(1, 5, 1.8)) {
		t.Fatal("expected ready when min/max match and autoscaling owns desired")
	}
}

func TestAsgCreateReady_GracePeriodMismatch(t *testing.T) {
	obs := ObservedServiceState{
		ASG:                       state.AWSDeployResource{Name: "lvx-srv-1"},
		ASGCapacityKnown:          true,
		ASGMinSize:                1,
		ASGMaxSize:                1,
		ASGDesiredCapacity:        1,
		ASGHealthCheckGracePeriod: 300,
	}
	if asgCreateReady(obs, fixedPlan(1, 1, 1)) {
		t.Fatal("expected not ready when health-check grace period is stale")
	}
}

func TestAsgCreateReady_CapacityUnknown(t *testing.T) {
	obs := ObservedServiceState{
		ASG: state.AWSDeployResource{Name: "lvx-srv-1"},
	}
	if asgCreateReady(obs, fixedPlan(1, 1, 1)) {
		t.Fatal("expected not ready when capacity is unknown")
	}
}

func TestAsgScalingPolicyReady_FixedNoPolicy(t *testing.T) {
	obs := ObservedServiceState{
		ASG:                         state.AWSDeployResource{Name: "asg-1"},
		ASGScalingPolicyTargetKnown: true,
	}
	if !asgScalingPolicyReady(obs, fixedPlan(1, 1, 1)) {
		t.Fatal("expected ready when fixed size and no policy")
	}
}

func TestAsgScalingPolicyReady_ElasticNeedsPolicy(t *testing.T) {
	obs := ObservedServiceState{
		ASG:                         state.AWSDeployResource{Name: "asg-1"},
		ASGScalingPolicyTargetKnown: true,
	}
	if asgScalingPolicyReady(obs, elasticPlan(1, 5, 1.8)) {
		t.Fatal("expected not ready when elastic and policy missing")
	}
}

func TestAsgScalingPolicyReady_ElasticTargetMatch(t *testing.T) {
	obs := ObservedServiceState{
		ASG:                         state.AWSDeployResource{Name: "asg-1"},
		ASGScalingPolicyTargetKnown: true,
		ASGScalingPolicyPresent:     true,
		ASGScalingPolicyTargetValue: 1.8,
		ASGScalingPolicySpecMatches: true,
	}
	if !asgScalingPolicyReady(obs, elasticPlan(1, 5, 1.8)) {
		t.Fatal("expected ready when policy target matches plan")
	}
	obs.ASGScalingPolicyTargetValue = 1.8005
	if asgScalingPolicyReady(obs, elasticPlan(1, 5, 1.8)) {
		t.Fatal("a distinct target must trigger policy reconciliation")
	}
}

func TestBuildServiceStepReadinessForPath_ASGScalingDrift(t *testing.T) {
	obs := ObservedServiceState{
		IAMRole:                   state.AWSDeployResource{ARN: "arn:role"},
		AuthPolicyPresent:         true,
		LogsPolicyUsageOK:         true,
		LogGroup:                  state.AWSDeployResource{Name: defaults.CloudWatchServiceLogGroup("prj", "srv")},
		SecurityGroup:             state.AWSDeployResource{ID: "sg-1"},
		TargetGroup:               state.AWSDeployResource{ARN: "arn:tg"},
		TargetGroupPortOK:         true,
		SGHasListenPortIngress:    true,
		LaunchTemplate:            state.AWSDeployResource{ID: "lt-1"},
		LTRootVolumeKnown:         true,
		LTRootVolumeGiB:           serviceRootVolumeGiB(),
		LTHasCloudWatchConfig:     true,
		LTHasServiceBootCommand:   true,
		LTHasAuthEnvConfig:        true,
		ASG:                       state.AWSDeployResource{Name: "asg-1"},
		ASGCapacityKnown:          true,
		ASGMinSize:                1,
		ASGMaxSize:                1,
		ASGDesiredCapacity:        1,
		ASGHealthCheckGracePeriod: asgHealthCheckGracePeriod,
	}
	ready := buildServiceStepReadinessForPath(obs, fixedPlan(2, 2, 2))
	if ready[types.StepAWSServiceCreateASG] {
		t.Fatal("expected create_asg not ready when scaling drifts")
	}
	if !ready[types.StepAWSServiceIAMCreate] {
		t.Fatal("expected other resources still ready")
	}
	if !ready[types.StepAWSServiceCreateLT] {
		t.Fatal("expected create_lt ready when root volume matches")
	}
}

func TestLaunchTemplateReady_RootVolumeTooSmall(t *testing.T) {
	obs := ObservedServiceState{
		LaunchTemplate:    state.AWSDeployResource{ID: "lt-1"},
		LTRootVolumeKnown: true,
		LTRootVolumeGiB:   100,
	}
	if launchTemplateReady(obs) {
		t.Fatal("expected create_lt not ready when root volume is smaller than AMI snapshot")
	}
}

func TestLaunchTemplateReady_RootVolumeOK(t *testing.T) {
	obs := ObservedServiceState{
		LaunchTemplate:          state.AWSDeployResource{ID: "lt-1"},
		LTRootVolumeKnown:       true,
		LTRootVolumeGiB:         serviceRootVolumeGiB(),
		LTHasCloudWatchConfig:   true,
		LTHasServiceBootCommand: true,
		LTHasAuthEnvConfig:      true,
	}
	if !launchTemplateReady(obs) {
		t.Fatal("expected create_lt ready when root volume is large enough")
	}
}

func TestLaunchTemplateReady_RequiresServiceBootCommand(t *testing.T) {
	obs := ObservedServiceState{
		LaunchTemplate:        state.AWSDeployResource{ID: "lt-1"},
		LTRootVolumeKnown:     true,
		LTRootVolumeGiB:       serviceRootVolumeGiB(),
		LTHasCloudWatchConfig: true,
		LTHasAuthEnvConfig:    true,
	}
	if launchTemplateReady(obs) {
		t.Fatal("expected create_lt not ready without docker start userdata")
	}
}

func TestServiceRootVolumeGiB_MatchesImageBuild(t *testing.T) {
	if serviceRootVolumeGiB() < 500 {
		t.Fatalf("service root volume %dGiB is smaller than typical image-build AMI snapshot", serviceRootVolumeGiB())
	}
}

func TestBuildServiceStepReadiness_AuthManifestDelete(t *testing.T) {
	obs := ObservedServiceState{AuthManifestPresent: true}
	ready := buildServiceStepReadiness(obs)
	if ready[types.StepAWSServiceAuthManifestDelete] {
		t.Fatal("delete should not be ready while auth manifest exists")
	}

	obs.AuthManifestPresent = false
	ready = buildServiceStepReadiness(obs)
	if !ready[types.StepAWSServiceAuthManifestDelete] {
		t.Fatal("delete should be ready when auth manifest absent")
	}
}

func TestBuildServiceStepReadiness_BootstrapListenerRule(t *testing.T) {
	obs := ObservedServiceState{}
	ready := buildServiceStepReadiness(obs)
	if ready[types.StepAWSServiceBootstrapListenerRuleCreate] {
		t.Fatal("create should not be ready without bootstrap rule")
	}
	if !ready[types.StepAWSServiceBootstrapListenerRuleDelete] {
		t.Fatal("delete should be ready when bootstrap rule absent")
	}

	obs.BootstrapListenerRule = state.AWSDeployResource{ARN: "arn:rule:boot"}
	ready = buildServiceStepReadiness(obs)
	if !ready[types.StepAWSServiceBootstrapListenerRuleCreate] {
		t.Fatal("create should be ready when bootstrap rule present")
	}
	if ready[types.StepAWSServiceBootstrapListenerRuleDelete] {
		t.Fatal("delete should not be ready when bootstrap rule present")
	}
}
