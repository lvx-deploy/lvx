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
	"fmt"
	"lvx-deploy/internal/types/state"
	"time"

	awstags "lvx-deploy/internal/deploy/providers/aws/tags"

	deploymeta "lvx-deploy/internal/deploy/deployment"
	"lvx-deploy/internal/deploy/steprunner"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
)

// Provider interface allows us to access AWS SDK clients without circular imports.
type Provider interface {
	ProjectID() string
	StagingBucket() string // returns the project S3 staging bucket name (auth manifests, etc.)
}

// Deployer orchestrates the deployment of a service in AWS (EC2/ASG-based).
type Deployer struct {
	clientFactory        ClientFactory
	clientSet            *Clients
	clientRegion         string
	operation            string
	provider             Provider
	service              types.Service
	state                *ServiceDeploymentState
	deployStepsFn        func(*deploymeta.NetworkDeployment) []deployStep
	deleteStepsFn        func(*deploymeta.ServiceDeployment) []deployStep
	auditServiceFn       func(context.Context) (*ServiceAuditResult, error)
	auditDeleteServiceFn func(context.Context, *deploymeta.ServiceDeployment) (*ServiceAuditResult, error)
	stepObserver         deploymeta.ServiceDeployStepObserver
	deployMode           deploymeta.ServiceDeployMode
	deleteMode           deploymeta.ServiceDeleteMode
}

type deployStep struct {
	key  string
	name string
	fn   func(context.Context) error
}

// ServiceDeploymentState tracks AWS resources created during service deployment.
type ServiceDeploymentState struct {
	Region             string
	VpcID              string
	ALBSecurityGroupID string
	SubnetIDs          []string
	PublicSubnetIDs    []string

	IAMRoleARN             string
	LogGroupName           string
	UsageLogGroupName      string // empty when the usage log group does not exist
	UsageLogRetentionDays  int32  // live retention of the usage log group (0 = never expires)
	LogsPolicyUsageOK      bool   // true when the logs inline policy covers the usage log group
	SecurityGroupID        string
	TargetGroupARN         string
	TargetGroupPort        int32 // observed TG port from Describe
	TargetGroupPortOK      bool  // true when TargetGroupPort matches desired listen_port
	SGHasListenPortIngress bool  // true when SG allows ALB → listen_port
	ListenerARN            string
	LaunchTemplateID       string
	AutoScalingGroupName   string

	BootstrapListenerRuleARN  string // ephemeral ALB rule for endpoint-less health checks
	BootstrapListenerRulePath string // e.g. /.lvx-deploy/bootstrap/<srv-id>

	AuthPolicyPresent   bool // true when the service auth and telemetry policy is reconciled
	AuthManifestPresent bool // true when .lvx-deploy/auth/<id>.json exists in the project bucket

	// Observed LT root volume from $Latest (audit). create_lt re-runs when too small
	// for the built AMI snapshot (image build uses EC2TempWorkerEBSVolumeGiB).
	LTRootVolumeKnown       bool
	LTRootVolumeGiB         int32
	LTHasCloudWatchConfig   bool // true when $Latest userdata references the service log group
	LTHasServiceBootCommand bool // true when $Latest userdata invokes the inference launcher
	LTHasAuthEnvConfig      bool // true when $Latest userdata configures lvx-auth sidecar boot

	// Observed ASG capacity from live Describe (audit). Used to decide whether
	// create_asg must re-run to reconcile scaling.
	ASGCapacityKnown          bool
	ASGMinSize                int32
	ASGMaxSize                int32
	ASGDesiredCapacity        int32
	ASGHealthCheckGracePeriod int32 // the live ELB grace period (seconds)

	ASGScalingPolicyTargetKnown bool
	ASGScalingPolicyPresent     bool
	ASGScalingPolicyTargetValue float64
	ASGScalingPolicySpecMatches bool
}

// NewDeployer creates a new AWS service deployer.
func NewDeployer(provider Provider, service types.Service, clientFactory ClientFactory) *Deployer {
	return &Deployer{
		provider:      provider,
		clientFactory: clientFactory,
		service:       service,
		state:         &ServiceDeploymentState{},
	}
}

// SetDeployStepObserver satisfies StepObservableServiceDeployer.
func (d *Deployer) SetDeployStepObserver(observer deploymeta.ServiceDeployStepObserver) {
	d.stepObserver = observer
}

// SetDeployMode satisfies ConfigurableServiceDeployer.
func (d *Deployer) SetDeployMode(mode deploymeta.ServiceDeployMode) {
	d.deployMode = mode
}

// SetDeleteMode satisfies ConfigurableServiceDeployer.
func (d *Deployer) SetDeleteMode(mode deploymeta.ServiceDeleteMode) {
	d.deleteMode = mode
}

// Deploy creates all AWS resources for the service.
func (d *Deployer) Deploy(ctx context.Context, network *deploymeta.NetworkDeployment) (*deploymeta.ServiceDeployment, error) {
	if err := validateScalingPlan(d.scalingCapacityPlan()); err != nil {
		return nil, err
	}
	d.operation = string(d.service.OnDeploy)
	if d.operation == "" {
		d.operation = "DEPLOY"
	}
	if network == nil {
		return nil, fmt.Errorf("network deployment is required")
	}

	if network != nil {
		d.state.Region = network.Region
		if network.Resources != nil {
			d.state.VpcID = network.Resources["vpc_id"]
			d.state.ALBSecurityGroupID = network.Resources["alb_sg_id"]
		}
		d.state.PublicSubnetIDs = network.PublicSubnetIDs
		if len(network.PrivateSubnetIDs) > 0 {
			d.state.SubnetIDs = network.PrivateSubnetIDs
		} else {
			d.state.SubnetIDs = network.PublicSubnetIDs
		}
		d.state.ListenerARN = network.ListenerARN
	}

	if d.state.Region == "" {
		return nil, fmt.Errorf("network deployment must specify a region")
	}
	if len(d.state.SubnetIDs) == 0 {
		return nil, fmt.Errorf("network deployment must provide at least one subnet ID")
	}

	mode := d.deployMode
	if mode == deploymeta.ServiceDeployMode(0) {
		mode = deploymeta.ServiceDeployModeFull
	}

	if err := d.bindImageAssets(ctx); err != nil {
		return nil, fmt.Errorf("failed to bind image assets: %w", err)
	}

	auditResult, err := d.auditService(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to audit service state before deploy: %w", err)
	}

	steps := d.stepsForMode(network, mode)
	if err := validateServiceSteps(steps, auditResult); err != nil {
		return nil, err
	}
	hasWork := d.stepsHaveDeployWork(auditResult, steps)

	if d.shouldEmitServiceLifecycleStart(mode, hasWork) {
		startKey := types.StepAWSServiceDeployStart
		if err := d.emitStepEvent(ctx, startKey, d.serviceStepDisplayName(startKey), state.StatusRunning, "", ""); err != nil {
			return nil, err
		}
	}

	executedSteps := make(map[string]bool)

	for _, step := range steps {
		var partial *deploymeta.ServiceDeployment
		result, err := steprunner.Run(ctx, steprunner.Step{Key: step.key, Name: d.serviceStepDisplayName(step.key), Execute: step.fn}, steprunner.Options{
			Ready: stepSatisfiedByAudit(auditResult, step.key), SkipReason: deploymeta.StepSkipReasonAlreadyExists,
			Observe:   d.emitStepEvent,
			OnFailure: func() { partial = d.buildDeploymentSnapshot(time.Now().UTC().Format(time.RFC3339)) },
		})
		if err != nil {
			if result.OperationFailed {
				return partial, err
			}
			return nil, err
		}
		if result.Skipped {
			continue
		}
		executedSteps[step.key] = true
		if mode == deploymeta.ServiceDeployModeProvisionOnly && step.key == types.StepAWSServiceCreateASGScalingPolicy {
			now := time.Now().UTC().Format(time.RFC3339)
			return d.finishProvisionDeployment(now, auditResult, executedSteps), nil
		}
	}

	now := time.Now().UTC().Format(time.RFC3339)
	deployment := d.buildDeploymentSnapshot(now)
	if mode == deploymeta.ServiceDeployModeProvisionOnly {
		deployment.ProvisionRequiresBootstrap = d.provisionRequiresBootstrap(auditResult, executedSteps)
	}

	if d.shouldEmitServiceLifecycleComplete(mode, hasWork, executedSteps) {
		completeKey := types.StepAWSServiceDeployComplete
		if err := d.emitStepEvent(ctx, completeKey, d.serviceStepDisplayName(completeKey), state.StatusSuccess, "", ""); err != nil {
			return nil, err
		}
	}

	return deployment, nil
}

// SnapshotDeployment returns the deployer's current in-memory AWS-validated resource snapshot.
func (d *Deployer) SnapshotDeployment() *deploymeta.ServiceDeployment {
	return d.buildDeploymentSnapshot(time.Now().UTC().Format(time.RFC3339))
}

func (d *Deployer) finishProvisionDeployment(now string, audit *ServiceAuditResult, executed map[string]bool) *deploymeta.ServiceDeployment {
	dep := d.buildDeploymentSnapshot(now)
	dep.ProvisionRequiresBootstrap = d.provisionRequiresBootstrap(audit, executed)
	return dep
}

func (d *Deployer) buildDeploymentSnapshot(now string) *deploymeta.ServiceDeployment {
	deployment := &deploymeta.ServiceDeployment{
		Provider:    "aws",
		ServiceID:   d.service.ID,
		ServiceName: d.service.DisplayName(),
		Region:      d.state.Region,
		Resources: map[string]string{
			types.ResourceKeyServiceIAMRole:               d.state.IAMRoleARN,
			types.ResourceKeyServiceLogGroup:              d.state.LogGroupName,
			types.ResourceKeyServiceUsageLogGroup:         d.state.UsageLogGroupName,
			types.ResourceKeyServiceSG:                    d.state.SecurityGroupID,
			types.ResourceKeyServiceTG:                    d.state.TargetGroupARN,
			types.ResourceKeyServiceLT:                    d.state.LaunchTemplateID,
			types.ResourceKeyServiceASG:                   d.state.AutoScalingGroupName,
			types.ResourceKeyServiceASGScalingPolicy:      d.asgScalingPolicyResourceName(),
			types.ResourceKeyServiceBootstrapListenerRule: d.state.BootstrapListenerRuleARN,
		},
		CreatedAt: now,
		UpdatedAt: now,
	}

	return deployment
}

// Delete removes all AWS resources for the service.
func (d *Deployer) Delete(ctx context.Context, deployment *deploymeta.ServiceDeployment) error {
	d.operation = "DELETE"
	if deployment != nil {
		d.state.Region = deployment.Region
		if deployment.ListenerARN != "" {
			d.state.ListenerARN = deployment.ListenerARN
		}
	}

	if d.shouldEmitDeleteStart() {
		if err := d.emitStepEvent(ctx, types.StepAWSServiceDeleteStart, types.ServiceStepDisplayName[types.StepAWSServiceDeleteStart], state.StatusRunning, "", ""); err != nil {
			return err
		}
	}

	auditResult, err := d.auditDeleteService(ctx, deployment)
	if err != nil {
		return fmt.Errorf("failed to audit service state before delete: %w", err)
	}

	if d.deleteMode == deploymeta.ServiceDeleteModeInitiateASG {
		if auditResult == nil {
			return fmt.Errorf("missing readiness binding for service ASG deletion")
		}
		if _, ok := auditResult.StepReadiness[types.StepAWSServiceDeleteASG]; !ok {
			return fmt.Errorf("missing readiness binding for service ASG deletion")
		}
		return d.initiateASGDeleteStep(ctx, auditResult)
	}

	steps := d.deleteSteps(deployment)
	if err := validateServiceSteps(steps, auditResult); err != nil {
		return err
	}
	for _, step := range steps {
		ready := d.journalDeleteStepSettled(step.key, auditResult) || stepSatisfiedByAudit(auditResult, step.key)
		clear := func() { d.clearServiceStateAfterDeleteStep(step.key) }
		_, err := steprunner.Run(ctx, steprunner.Step{Key: step.key, Name: step.name, Execute: step.fn}, steprunner.Options{
			Ready: ready, SkipReason: d.deleteStepSkipReason(step.key, auditResult), Observe: d.emitStepEvent,
			AfterSkip: clear, AfterExecute: clear,
		})
		if err != nil {
			return err
		}
	}

	if err := d.emitStepEvent(ctx, types.StepAWSServiceDeleteComplete, types.ServiceStepDisplayName[types.StepAWSServiceDeleteComplete], state.StatusSuccess, "", ""); err != nil {
		return err
	}

	return nil
}

// initiateASGDeleteStep ForceDeletes the ASG (or skips if already gone) and leaves
// the delete_asg journal step running so the orchestrator can wait across services.
func (d *Deployer) initiateASGDeleteStep(ctx context.Context, auditResult *ServiceAuditResult) error {
	stepKey := types.StepAWSServiceDeleteASG
	stepName := types.ServiceStepDisplayName[stepKey]

	_, err := steprunner.Run(ctx, steprunner.Step{Key: stepKey, Name: stepName, Execute: d.initiateAutoScalingGroupDelete}, steprunner.Options{
		Ready: stepSatisfiedByAudit(auditResult, stepKey), SkipReason: d.deleteStepSkipReason(stepKey, auditResult),
		Observe: d.emitStepEvent, LeaveRunning: true,
		AfterSkip: func() { d.clearServiceStateAfterDeleteStep(stepKey) },
	})
	// A successful initiation stays running until the orchestrator's ASG watch settles.
	return err
}

func (d *Deployer) auditService(ctx context.Context) (*ServiceAuditResult, error) {
	if d.auditServiceFn != nil {
		return d.auditServiceFn(ctx)
	}
	return d.AuditService(ctx)
}

func (d *Deployer) auditDeleteService(ctx context.Context, deployment *deploymeta.ServiceDeployment) (*ServiceAuditResult, error) {
	if d.auditDeleteServiceFn != nil {
		return d.auditDeleteServiceFn(ctx, deployment)
	}
	return d.AuditDeleteService(ctx, deployment)
}

func stepSatisfiedByAudit(result *ServiceAuditResult, stepKey string) bool {
	if result == nil || result.StepReadiness == nil {
		return false
	}
	return result.StepReadiness[stepKey]
}

func (d *Deployer) journalDeleteStepStatus(stepKey string) (state.Status, bool) {
	journal := d.service.State.DeployJournal
	if journal == nil || journal.Steps == nil {
		return "", false
	}
	step, ok := journal.Steps[stepKey]
	if !ok {
		return "", false
	}
	return step.Status, true
}

func (d *Deployer) journalDeleteStepSettled(stepKey string, auditResult *ServiceAuditResult) bool {
	status, ok := d.journalDeleteStepStatus(stepKey)
	if ok {
		return status == state.StatusSuccess || status == state.StatusSkipped
	}
	// Compact journals (and never-recorded steps) fall back to live AWS audit readiness.
	return stepSatisfiedByAudit(auditResult, stepKey)
}

func (d *Deployer) shouldEmitDeleteStart() bool {
	if d.deleteMode == deploymeta.ServiceDeleteModeInitiateASG {
		return true
	}
	status, ok := d.journalDeleteStepStatus(types.StepAWSServiceDeleteStart)
	if !ok {
		return true
	}
	return status == state.StatusFailed
}

func (d *Deployer) stepsForMode(network *deploymeta.NetworkDeployment, mode deploymeta.ServiceDeployMode) []deployStep {
	all := d.deploySteps(network)
	var phase types.StepPhase
	switch mode {
	case deploymeta.ServiceDeployModeProvisionOnly:
		phase = types.StepPhaseProvision
	case deploymeta.ServiceDeployModeBootstrapOnly:
		phase = types.StepPhaseBootstrap
	case deploymeta.ServiceDeployModeBootstrapRoutingOnly:
		phase = types.StepPhaseRouting
	default:
		return all
	}
	phases := make(map[string]types.StepPhase)
	for _, descriptor := range types.ServiceSteps.Steps(types.StepSequenceDeploy) {
		phases[descriptor.Key] = descriptor.Phase
	}
	out := make([]deployStep, 0, len(all))
	for _, step := range all {
		if phases[step.key] == phase {
			out = append(out, step)
		}
	}
	return out
}

func (d *Deployer) deploySteps(network *deploymeta.NetworkDeployment) []deployStep {
	if d.deployStepsFn != nil {
		return d.deployStepsFn(network)
	}
	return bindServiceSteps(types.StepSequenceDeploy, map[string]func(context.Context) error{
		types.StepAWSServiceIAMCreate:                   d.createIAMRole,
		types.StepAWSServiceLogsCreate:                  d.createServiceLogGroup,
		types.StepAWSServiceUsageLogsReconcile:          d.reconcileUsageLogGroup,
		types.StepAWSServiceSGCreate:                    d.createServiceSecurityGroup,
		types.StepAWSServiceTGCreate:                    d.createServiceTargetGroup,
		types.StepAWSServiceCreateLT:                    d.createLaunchTemplate,
		types.StepAWSServiceCreateASG:                   d.createAutoScalingGroup,
		types.StepAWSServiceCreateASGScalingPolicy:      d.reconcileAutoScalingScalingPolicy,
		types.StepAWSServiceBootstrapListenerRuleCreate: d.createBootstrapListenerRule,
		types.StepAWSServiceWaitInstance:                d.waitForInstance,
		types.StepAWSServiceWaitReady:                   d.waitForReady,
	})
}

func (d *Deployer) deleteSteps(deployment *deploymeta.ServiceDeployment) []deployStep {
	if d.deleteStepsFn != nil {
		return d.deleteStepsFn(deployment)
	}
	return bindServiceSteps(types.StepSequenceDelete, map[string]func(context.Context) error{
		types.StepAWSServiceDeleteASG:                   d.deleteAutoScalingGroup,
		types.StepAWSServiceDeleteLT:                    d.deleteLaunchTemplate,
		types.StepAWSServiceBootstrapListenerRuleDelete: d.deleteBootstrapListenerRule,
		types.StepAWSServiceDeleteTG:                    d.deleteServiceTargetGroup,
		types.StepAWSServiceDeleteSG:                    d.deleteServiceSecurityGroup,
		types.StepAWSServiceDeleteIAM:                   d.deleteIAMRole,
		types.StepAWSServiceAuthManifestDelete:          d.deleteServiceAuthManifest,
		types.StepAWSServiceScalingTelemetryDelete:      d.deleteScalingTelemetry,
		types.StepAWSServiceLogsDelete:                  d.deleteServiceLogGroup,
	})
}

// Binding order comes from the catalog; resource-specific implementations stay local.
func bindServiceSteps(sequence types.StepSequence, bindings map[string]func(context.Context) error) []deployStep {
	var steps []deployStep
	for _, descriptor := range types.ServiceSteps.Steps(sequence) {
		if descriptor.Phase == types.StepPhaseLifecycle {
			continue
		}
		steps = append(steps, deployStep{key: descriptor.Key, name: descriptor.Name, fn: bindings[descriptor.Key]})
	}
	return steps
}

func validateServiceSteps(steps []deployStep, audit *ServiceAuditResult) error {
	for _, step := range steps {
		if step.fn == nil {
			return fmt.Errorf("missing execute binding for service step %s", step.key)
		}
		if audit == nil {
			return fmt.Errorf("missing readiness binding for service step %s", step.key)
		}
		if _, ok := audit.StepReadiness[step.key]; !ok {
			return fmt.Errorf("missing readiness binding for service step %s", step.key)
		}
	}
	return nil
}

// lvxTagMap returns standardized LVX tags for a service resource.
func (d *Deployer) lvxTagMap(resource string, linkedIDs map[string]string) map[string]string {
	return awstags.BuildLvxTagMap(awstags.Context{
		ProjectID:   d.provider.ProjectID(),
		Component:   "service",
		ComponentID: d.service.ID,
		LinkedIDs:   linkedIDs,
		Resource:    resource,
	})
}

// serviceRegion returns the AWS region for this service (from state or plan).
func (d *Deployer) serviceRegion() string {
	return d.state.Region
}

func (d *Deployer) stepsHaveDeployWork(audit *ServiceAuditResult, steps []deployStep) bool {
	for _, step := range steps {
		if !stepSatisfiedByAudit(audit, step.key) {
			return true
		}
	}
	return false
}

func (d *Deployer) shouldEmitServiceLifecycleStart(mode deploymeta.ServiceDeployMode, hasWork bool) bool {
	if mode == deploymeta.ServiceDeployModeBootstrapOnly || mode == deploymeta.ServiceDeployModeBootstrapRoutingOnly {
		return false
	}
	if d.service.OnDeploy == common.ActionUpdate && !hasWork {
		return false
	}
	return true
}

func (d *Deployer) shouldEmitServiceLifecycleComplete(mode deploymeta.ServiceDeployMode, hasWork bool, executed map[string]bool) bool {
	if mode == deploymeta.ServiceDeployModeProvisionOnly ||
		mode == deploymeta.ServiceDeployModeBootstrapOnly ||
		mode == deploymeta.ServiceDeployModeBootstrapRoutingOnly {
		return false
	}
	if d.service.OnDeploy == common.ActionUpdate && !hasWork && len(executed) == 0 {
		return false
	}
	return true
}

func (d *Deployer) serviceStepDisplayName(key string) string {
	if d.service.OnDeploy == common.ActionUpdate {
		if label, ok := types.ServiceStepUpdateDisplayName[key]; ok && label != "" {
			return label
		}
	}
	if label, ok := types.ServiceStepDisplayName[key]; ok && label != "" {
		return label
	}
	return key
}

// emitStepEvent notifies the registered observer of a step transition.
// It is a no-op when no observer is registered.
func (d *Deployer) emitStepEvent(_ context.Context, stepKey, stepName string, status state.Status, message, errMsg string) error {
	if d.stepObserver == nil {
		return nil
	}

	event := deploymeta.StepEvent{
		Component: "service", ComponentID: d.service.ID, Operation: d.operation,
		StepKey:   stepKey,
		StepName:  stepName,
		Status:    status,
		Message:   message,
		Error:     errMsg,
		Timestamp: time.Now().UTC().Format(time.RFC3339),
	}

	return d.stepObserver(event)
}

func (d *Deployer) deleteStepSkipReason(stepKey string, auditResult *ServiceAuditResult) string {
	if status, ok := d.journalDeleteStepStatus(stepKey); ok {
		switch status {
		case state.StatusSuccess:
			return "already completed in a previous deploy"
		case state.StatusSkipped:
			return "already marked skipped in the journal"
		}
	}
	if stepSatisfiedByAudit(auditResult, stepKey) {
		return "already removed in AWS"
	}
	return ""
}

// emitStepProgress notifies the observer of in-step progress without completing the step.
func (d *Deployer) emitStepProgress(_ context.Context, stepKey, message string) error {
	if d.stepObserver == nil {
		return nil
	}

	stepName := types.ServiceStepDisplayName[stepKey]
	if stepName == "" {
		stepName = stepKey
	}

	return d.stepObserver(deploymeta.StepEvent{
		Component: "service", ComponentID: d.service.ID, Operation: d.operation,
		StepKey:   stepKey,
		StepName:  stepName,
		Status:    state.StatusProgress,
		Message:   message,
		Timestamp: time.Now().UTC().Format(time.RFC3339),
	})
}
