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

package types

// --------------------
// Canonical Step Keys - Service Deployment
// --------------------
//
// These are stable identifiers for journaling/resume + mapping to UI text.
// They should not change casually; if you rename/replace them, treat as a schema migration.
//
// User-facing ALB routes are owned by endpoints. Services may also own an ephemeral
// bootstrap listener rule so ELB target health works before any endpoint exists.

const (
	// Deploy (high-level)
	StepAWSServiceDeployStart    = "aws.service.deploy.start"
	StepAWSServiceDeployComplete = "aws.service.deploy.complete"

	// IAM
	StepAWSServiceIAMCreate = "aws.service.iam.create"

	// Observability
	StepAWSServiceLogsCreate         = "aws.service.logs.create"
	StepAWSServiceUsageLogsReconcile = "aws.service.usage_logs.reconcile"

	// Instance resources
	StepAWSServiceSGCreate               = "aws.service.sg.create"
	StepAWSServiceTGCreate               = "aws.service.tg.create"
	StepAWSServiceCreateLT               = "aws.service.ec2.create_lt"
	StepAWSServiceCreateASG              = "aws.service.ec2.create_asg"
	StepAWSServiceCreateASGScalingPolicy = "aws.service.ec2.create_asg_scaling_policy"
	StepAWSServiceWaitInstance           = "aws.service.ec2.wait_instance"
	StepAWSServiceWaitReady              = "aws.service.bootstrap.wait_ready"

	// Bootstrap routing (ephemeral ALB rule so TG health checks run without an endpoint)
	StepAWSServiceBootstrapListenerRuleCreate = "aws.service.bootstrap.listener_rule.create"

	// Delete (high-level)
	StepAWSServiceDeleteStart    = "aws.service.delete.start"
	StepAWSServiceDeleteComplete = "aws.service.delete.complete"

	// Delete steps
	StepAWSServiceDeleteASG                   = "aws.service.ec2.delete_asg"
	StepAWSServiceDeleteLT                    = "aws.service.ec2.delete_lt"
	StepAWSServiceBootstrapListenerRuleDelete = "aws.service.bootstrap.listener_rule.delete"
	StepAWSServiceDeleteTG                    = "aws.service.tg.delete"
	StepAWSServiceDeleteSG                    = "aws.service.sg.delete"
	StepAWSServiceDeleteIAM                   = "aws.service.iam.delete"
	StepAWSServiceAuthManifestDelete          = "aws.service.auth_manifest.delete"
	StepAWSServiceScalingTelemetryDelete      = "aws.service.scaling_telemetry.delete"
	StepAWSServiceLogsDelete                  = "aws.service.logs.delete"
)

// ServiceSteps owns stable journal metadata; accessor methods return independent copies.
var ServiceSteps = newStepCatalog([]StepDescriptor{
	{Key: StepAWSServiceDeployStart, Name: "Start service deployment", UpdateName: "Start service update", Meta: StepMeta{Group: StepGroupLifecycle, Order: 1, Visible: false}, Phase: StepPhaseLifecycle, Sequences: StepSequenceDeploy},
	{Key: StepAWSServiceIAMCreate, Name: "Create IAM role", UpdateName: "Reconcile IAM role", Meta: StepMeta{Group: "iam", Order: 1, Visible: true}, Phase: StepPhaseProvision, Sequences: StepSequenceDeploy},
	{Key: StepAWSServiceLogsCreate, Name: "Create CloudWatch log group", UpdateName: "Reconcile CloudWatch log group", Meta: StepMeta{Group: "observability", Order: 1, Visible: true}, Phase: StepPhaseProvision, Sequences: StepSequenceDeploy},
	{Key: StepAWSServiceUsageLogsReconcile, Name: "Create usage log group", UpdateName: "Reconcile usage log group", Meta: StepMeta{Group: "observability", Order: 2, Visible: true}, Phase: StepPhaseProvision, Sequences: StepSequenceDeploy},
	{Key: StepAWSServiceSGCreate, Name: "Create security group", UpdateName: "Reconcile security group", Meta: StepMeta{Group: "instance", Order: 1, Visible: true}, Phase: StepPhaseProvision, Sequences: StepSequenceDeploy},
	{Key: StepAWSServiceTGCreate, Name: "Create target group", UpdateName: "Reconcile target group", Meta: StepMeta{Group: "instance", Order: 2, Visible: true}, Phase: StepPhaseProvision, Sequences: StepSequenceDeploy},
	{Key: StepAWSServiceCreateLT, Name: "Create launch template", UpdateName: "Reconcile launch template", Meta: StepMeta{Group: "instance", Order: 3, Visible: true}, Phase: StepPhaseProvision, Sequences: StepSequenceDeploy},
	{Key: StepAWSServiceCreateASG, Name: "Create auto-scaling group", UpdateName: "Update auto-scaling group capacity", Meta: StepMeta{Group: "instance", Order: 4, Visible: true}, Phase: StepPhaseProvision, Sequences: StepSequenceDeploy},
	{Key: StepAWSServiceCreateASGScalingPolicy, Name: "Configure autoscaling policy", UpdateName: "Reconcile autoscaling policy", Meta: StepMeta{Group: "instance", Order: 5, Visible: true}, Phase: StepPhaseProvision, Sequences: StepSequenceDeploy},
	{Key: StepAWSServiceBootstrapListenerRuleCreate, Name: "Create temporary listener rule", UpdateName: "Create temporary listener rule", Meta: StepMeta{Group: "instance", Order: 6, Visible: true}, Phase: StepPhaseRouting, Sequences: StepSequenceDeploy},
	{Key: StepAWSServiceWaitInstance, Name: "Wait for EC2 instance(s) (may take a few minutes)", UpdateName: "Verify EC2 capacity (quick when no new instances launch)", Meta: StepMeta{Group: "instance", Order: 7, Visible: true}, Phase: StepPhaseBootstrap, Sequences: StepSequenceDeploy},
	{Key: StepAWSServiceWaitReady, Name: "Wait for inference server (usually 5-10 min with built launch image)", UpdateName: "Verify inference health after scaling (usually quick on UPDATE)", Meta: StepMeta{Group: "instance", Order: 8, Visible: true}, Phase: StepPhaseBootstrap, Sequences: StepSequenceDeploy},
	{Key: StepAWSServiceDeployComplete, Name: "Complete service deployment", UpdateName: "Complete service update", Meta: StepMeta{Group: StepGroupLifecycle, Order: 999, Visible: false}, Phase: StepPhaseLifecycle, Sequences: StepSequenceDeploy},
	{Key: StepAWSServiceDeleteStart, Name: "Start service deletion", Meta: StepMeta{Group: StepGroupLifecycle, Order: 1, Visible: false}, Phase: StepPhaseLifecycle, Sequences: StepSequenceDelete},
	{Key: StepAWSServiceDeleteASG, Name: "Delete auto-scaling group (may take 10+ minutes)", Meta: StepMeta{Group: "instance", Order: 1, Visible: true}, Phase: StepPhaseDelete, Sequences: StepSequenceDelete},
	{Key: StepAWSServiceDeleteLT, Name: "Delete launch template", Meta: StepMeta{Group: "instance", Order: 2, Visible: true}, Phase: StepPhaseDelete, Sequences: StepSequenceDelete},
	{Key: StepAWSServiceBootstrapListenerRuleDelete, Name: "Delete temporary listener rule", Meta: StepMeta{Group: "instance", Order: 3, Visible: true}, Phase: StepPhaseDelete, Sequences: StepSequenceDelete},
	{Key: StepAWSServiceDeleteTG, Name: "Delete target group", Meta: StepMeta{Group: "instance", Order: 4, Visible: true}, Phase: StepPhaseDelete, Sequences: StepSequenceDelete},
	{Key: StepAWSServiceDeleteSG, Name: "Delete security group", Meta: StepMeta{Group: "instance", Order: 5, Visible: true}, Phase: StepPhaseDelete, Sequences: StepSequenceDelete},
	{Key: StepAWSServiceDeleteIAM, Name: "Delete IAM role", Meta: StepMeta{Group: "iam", Order: 1, Visible: true}, Phase: StepPhaseDelete, Sequences: StepSequenceDelete},
	{Key: StepAWSServiceAuthManifestDelete, Name: "Delete service auth manifest from S3", Meta: StepMeta{Group: "storage", Order: 1, Visible: true}, Phase: StepPhaseDelete, Sequences: StepSequenceDelete},
	{Key: StepAWSServiceScalingTelemetryDelete, Name: "Delete service scaling telemetry from S3", Meta: StepMeta{Group: "storage", Order: 2, Visible: true}, Phase: StepPhaseDelete, Sequences: StepSequenceDelete},
	{Key: StepAWSServiceLogsDelete, Name: "Delete CloudWatch log group", Meta: StepMeta{Group: "observability", Order: 1, Visible: true}, Phase: StepPhaseDelete, Sequences: StepSequenceDelete},
	{Key: StepAWSServiceDeleteComplete, Name: "Complete service deletion", Meta: StepMeta{Group: StepGroupLifecycle, Order: 999, Visible: false}, Phase: StepPhaseLifecycle, Sequences: StepSequenceDelete},
})

// Compatibility views are derived from the catalog, never hand-maintained.
var (
	AWSServiceDeployStepOrder    = ServiceSteps.Order(StepSequenceDeploy)
	AWSServiceDeleteStepOrder    = ServiceSteps.Order(StepSequenceDelete)
	ServiceStepMetadata          = ServiceSteps.Metadata()
	ServiceStepDisplayName       = ServiceSteps.Labels(false)
	ServiceStepUpdateDisplayName = ServiceSteps.Labels(true)
)

// Resource keys for service journal breadcrumbs.
// These are stable identifiers; treat renames as schema migrations.
const (
	ResourceKeyServiceIAMRole               = "aws.service.iam_role"
	ResourceKeyServiceLogGroup              = "aws.service.log_group"
	ResourceKeyServiceUsageLogGroup         = "aws.service.usage_log_group"
	ResourceKeyServiceSG                    = "aws.service.security_group"
	ResourceKeyServiceTG                    = "aws.service.target_group"
	ResourceKeyServiceLT                    = "aws.service.launch_template"
	ResourceKeyServiceASG                   = "aws.service.asg"
	ResourceKeyServiceASGScalingPolicy      = "aws.service.asg_scaling_policy"
	ResourceKeyServiceBootstrapListenerRule = "aws.service.bootstrap.listener_rule"
)
