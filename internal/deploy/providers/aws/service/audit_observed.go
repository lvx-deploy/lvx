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

	"lvx-deploy/internal/clioutput"
	deploymeta "lvx-deploy/internal/deploy/deployment"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/state"
)

// ServiceAuditResult is the AWS reality snapshot used to decide which service
// deployment steps to run vs skip.
// The journal is NOT the source of truth for readiness decisions - live AWS scans are.
type ServiceAuditResult struct {
	Observed      ObservedServiceState
	StepReadiness map[string]bool
}

// ObservedServiceState represents the live AWS state of a service's resources.
type ObservedServiceState struct {
	IAMRole        state.AWSDeployResource
	LogGroup       state.AWSDeployResource
	SecurityGroup  state.AWSDeployResource
	TargetGroup    state.AWSDeployResource
	LaunchTemplate state.AWSDeployResource
	ASG            state.AWSDeployResource

	BootstrapListenerRule state.AWSDeployResource

	TargetGroupPortOK      bool // true when live TG port matches desired listen_port
	SGHasListenPortIngress bool // true when SG allows ALB → listen_port

	// LT root volume from $Latest; create_lt re-runs when smaller than the AMI snapshot.
	LTRootVolumeKnown       bool
	LTRootVolumeGiB         int32
	LTHasCloudWatchConfig   bool // true when $Latest userdata references the service log group
	LTHasServiceBootCommand bool // true when $Latest userdata invokes the inference launcher
	LTHasAuthEnvConfig      bool // true when $Latest userdata configures lvx-auth sidecar boot

	ASGCapacityKnown          bool // ASG capacity from live Describe; used to decide whether create_asg must re-run.
	ASGMinSize                int32
	ASGMaxSize                int32
	ASGDesiredCapacity        int32
	ASGHealthCheckGracePeriod int32 // the live ELB grace period (seconds)

	ASGScalingPolicyTargetKnown bool
	ASGScalingPolicyPresent     bool
	ASGScalingPolicyTargetValue float64
	ASGScalingPolicySpecMatches bool

	AuthPolicyPresent bool // true when the service auth and telemetry policy is reconciled

	// Usage logging (see usage_logs.go).
	UsageLogGroup     state.AWSDeployResource
	UsageLogsOK       bool // true when the usage log group already matches the plan (existence + retention)
	LogsPolicyUsageOK bool // true when the instance logs inline policy covers the usage log group

	AuthManifestPresent bool // true when .lvx-deploy/auth/<id>.json exists in the project bucket
}

// AuditService scans live AWS state for the service's resources and returns a
// readiness map that the deploy loop uses to skip already-completed steps.
func (d *Deployer) AuditService(ctx context.Context) (*ServiceAuditResult, error) {
	d.hydrateServiceStateFromJournal(d.service.State)
	if err := d.discoverServiceResources(ctx); err != nil {
		if isTransientAPIError(err) {
			clioutput.WarnNotice(ctx, "service audit: live discovery unavailable (%v); using journal hints", err)
		} else {
			return nil, err
		}
	}
	if err := d.reconcileServiceStateAgainstAWS(ctx); err != nil {
		if isTransientAPIError(err) {
			clioutput.WarnNotice(ctx, "service audit: live reconcile unavailable (%v); using journal hints", err)
		} else {
			return nil, err
		}
	}

	observed := observedFromServiceDeploymentState(d.state)
	observed.UsageLogsOK = d.usageLogsOK()
	capPlan := d.scalingCapacityPlan()

	readiness := buildServiceStepReadinessForPath(observed, capPlan)
	if d.deployMode == deploymeta.ServiceDeployModeBootstrapOnly {
		applyBootstrapFinalizeReadiness(readiness)
	}

	return &ServiceAuditResult{
		Observed:      observed,
		StepReadiness: readiness,
	}, nil
}

// hydrateServiceStateFromJournal seeds the deployment state with IDs/ARNs recorded
// in the service's journal. These act as hints for tag-based discovery (not truth).
func (d *Deployer) hydrateServiceStateFromJournal(state types.ServiceState) {
	if state.DeployJournal == nil {
		return
	}

	res := state.DeployJournal.Resources
	if res == nil {
		return
	}

	if r, ok := res[types.ResourceKeyServiceIAMRole]; ok {
		d.state.IAMRoleARN = r.ARN
	}
	if r, ok := res[types.ResourceKeyServiceLogGroup]; ok {
		d.state.LogGroupName = r.Name
		if d.state.LogGroupName == "" {
			d.state.LogGroupName = r.ID
		}
	}
	if r, ok := res[types.ResourceKeyServiceUsageLogGroup]; ok {
		d.state.UsageLogGroupName = r.Name
	}
	if r, ok := res[types.ResourceKeyServiceSG]; ok {
		d.state.SecurityGroupID = r.ID
	}
	if r, ok := res[types.ResourceKeyServiceTG]; ok {
		d.state.TargetGroupARN = r.ARN
	}
	if r, ok := res[types.ResourceKeyServiceLT]; ok {
		d.state.LaunchTemplateID = r.ID
	}
	if r, ok := res[types.ResourceKeyServiceASG]; ok {
		d.state.AutoScalingGroupName = r.Name
	}
	if r, ok := res[types.ResourceKeyServiceBootstrapListenerRule]; ok {
		d.state.BootstrapListenerRuleARN = r.ARN
	}
}

// hydrateServiceStateFromDeployment seeds state from a ServiceDeployment record,
// used in the delete audit path.
func (d *Deployer) hydrateServiceStateFromDeployment(dep *deploymeta.ServiceDeployment) {
	if dep == nil {
		return
	}
	if dep.Region != "" {
		d.state.Region = dep.Region
	}
	if v, ok := dep.Resources[types.ResourceKeyServiceIAMRole]; ok {
		d.state.IAMRoleARN = v
	}
	if v, ok := dep.Resources[types.ResourceKeyServiceLogGroup]; ok {
		d.state.LogGroupName = v
	}
	if v, ok := dep.Resources[types.ResourceKeyServiceUsageLogGroup]; ok {
		d.state.UsageLogGroupName = v
	}
	if v, ok := dep.Resources[types.ResourceKeyServiceSG]; ok {
		d.state.SecurityGroupID = v
	}
	if v, ok := dep.Resources[types.ResourceKeyServiceTG]; ok {
		d.state.TargetGroupARN = v
	}
	if v, ok := dep.Resources[types.ResourceKeyServiceLT]; ok {
		d.state.LaunchTemplateID = v
	}
	if v, ok := dep.Resources[types.ResourceKeyServiceASG]; ok {
		d.state.AutoScalingGroupName = v
	}
	if v, ok := dep.Resources[types.ResourceKeyServiceBootstrapListenerRule]; ok {
		d.state.BootstrapListenerRuleARN = v
	}
	if dep.ListenerARN != "" {
		d.state.ListenerARN = dep.ListenerARN
	}
}

// observedFromServiceDeploymentState converts the current DeploymentState into
// an ObservedServiceState used by the readiness map builder.
func observedFromServiceDeploymentState(depState *ServiceDeploymentState) ObservedServiceState {
	if depState == nil {
		return ObservedServiceState{}
	}
	return ObservedServiceState{
		IAMRole:                     state.AWSDeployResource{ARN: depState.IAMRoleARN},
		LogGroup:                    state.AWSDeployResource{Name: depState.LogGroupName},
		UsageLogGroup:               state.AWSDeployResource{Name: depState.UsageLogGroupName},
		LogsPolicyUsageOK:           depState.LogsPolicyUsageOK,
		SecurityGroup:               state.AWSDeployResource{ID: depState.SecurityGroupID},
		TargetGroup:                 state.AWSDeployResource{ARN: depState.TargetGroupARN},
		LaunchTemplate:              state.AWSDeployResource{ID: depState.LaunchTemplateID},
		ASG:                         state.AWSDeployResource{Name: depState.AutoScalingGroupName},
		BootstrapListenerRule:       state.AWSDeployResource{ARN: depState.BootstrapListenerRuleARN},
		TargetGroupPortOK:           depState.TargetGroupPortOK,
		SGHasListenPortIngress:      depState.SGHasListenPortIngress,
		LTRootVolumeKnown:           depState.LTRootVolumeKnown,
		LTRootVolumeGiB:             depState.LTRootVolumeGiB,
		LTHasCloudWatchConfig:       depState.LTHasCloudWatchConfig,
		LTHasServiceBootCommand:     depState.LTHasServiceBootCommand,
		LTHasAuthEnvConfig:          depState.LTHasAuthEnvConfig,
		ASGCapacityKnown:            depState.ASGCapacityKnown,
		ASGMinSize:                  depState.ASGMinSize,
		ASGMaxSize:                  depState.ASGMaxSize,
		ASGDesiredCapacity:          depState.ASGDesiredCapacity,
		ASGHealthCheckGracePeriod:   depState.ASGHealthCheckGracePeriod,
		ASGScalingPolicyTargetKnown: depState.ASGScalingPolicyTargetKnown,
		ASGScalingPolicyPresent:     depState.ASGScalingPolicyPresent,
		ASGScalingPolicyTargetValue: depState.ASGScalingPolicyTargetValue,
		ASGScalingPolicySpecMatches: depState.ASGScalingPolicySpecMatches,
		AuthPolicyPresent:           depState.AuthPolicyPresent,
		AuthManifestPresent:         depState.AuthManifestPresent,
	}
}
