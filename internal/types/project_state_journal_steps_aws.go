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
// Canonical Step Keys - Project Shell Delete
// --------------------

const (
	StepAWSProjectDeleteStart    = "aws.project.delete.start"
	StepAWSProjectDeleteComplete = "aws.project.delete.complete"

	StepAWSProjectStagingDrain         = "aws.project.staging.drain"
	StepAWSProjectWorkerSGDelete       = "aws.project.worker_sg.delete"
	StepAWSProjectWorkerIAMDelete      = "aws.project.worker_iam.delete"
	StepAWSProjectLogsDelete           = "aws.project.logs.delete"
	StepAWSProjectRuntimeCacheDelete   = "aws.project.runtime_cache.delete"
	StepAWSProjectStorageEmpty         = "aws.project.storage.empty"
	StepAWSProjectStorageDelete        = "aws.project.storage.delete"
	StepAWSProjectBootstrapStackDelete = "aws.project.bootstrap_stack.delete"
)

// AWSProjectShellDeleteStepOrder defines the canonical delete order for project shell teardown.
// ProjectSteps is the canonical owner of journal metadata and operation order.
var ProjectSteps = newStepCatalog([]StepDescriptor{
	{Key: StepAWSProjectDeleteStart, Name: "Start project shell deletion", Meta: StepMeta{Group: StepGroupLifecycle, Order: 1, Visible: false}, Phase: StepPhaseLifecycle, Placements: []StepPlacement{{Sequence: StepSequenceDelete, Position: 1}}},
	{Key: StepAWSProjectStagingDrain, Name: "Drain staging workers", Meta: StepMeta{Group: "staging", Order: 1, Visible: true}, Phase: StepPhaseDelete, Placements: []StepPlacement{{Sequence: StepSequenceDelete, Position: 2}}},
	{Key: StepAWSProjectWorkerSGDelete, Name: "Delete worker security groups", Meta: StepMeta{Group: "network", Order: 1, Visible: true}, Phase: StepPhaseDelete, Placements: []StepPlacement{{Sequence: StepSequenceDelete, Position: 3}}},
	{Key: StepAWSProjectWorkerIAMDelete, Name: "Delete worker IAM roles", Meta: StepMeta{Group: "iam", Order: 1, Visible: true}, Phase: StepPhaseDelete, Placements: []StepPlacement{{Sequence: StepSequenceDelete, Position: 4}}},
	{Key: StepAWSProjectLogsDelete, Name: "Delete staging CloudWatch log groups", Meta: StepMeta{Group: "logs", Order: 1, Visible: true}, Phase: StepPhaseDelete, Placements: []StepPlacement{{Sequence: StepSequenceDelete, Position: 5}}},
	{Key: StepAWSProjectRuntimeCacheDelete, Name: "Delete ECR runtime caches and pull-through rule", Meta: StepMeta{Group: "ecr", Order: 1, Visible: true}, Phase: StepPhaseDelete, Placements: []StepPlacement{{Sequence: StepSequenceDelete, Position: 6}}},
	{Key: StepAWSProjectStorageEmpty, Name: "Empty staging bucket", Meta: StepMeta{Group: "s3", Order: 1, Visible: true}, Phase: StepPhaseDelete, Placements: []StepPlacement{{Sequence: StepSequenceDelete, Position: 7}}},
	{Key: StepAWSProjectStorageDelete, Name: "Delete staging bucket", Meta: StepMeta{Group: "s3", Order: 2, Visible: true}, Phase: StepPhaseDelete, Placements: []StepPlacement{{Sequence: StepSequenceDelete, Position: 8}}},
	{Key: StepAWSProjectBootstrapStackDelete, Name: "Delete bootstrap CloudFormation stack", Meta: StepMeta{Group: "bootstrap", Order: 1, Visible: true}, Phase: StepPhaseDelete, Placements: []StepPlacement{{Sequence: StepSequenceDelete, Position: 9}}},
	{Key: StepAWSProjectDeleteComplete, Name: "Complete project shell deletion", Meta: StepMeta{Group: StepGroupLifecycle, Order: 999, Visible: false}, Phase: StepPhaseLifecycle, Placements: []StepPlacement{{Sequence: StepSequenceDelete, Position: 10}}},
})

var (
	AWSProjectShellDeleteStepOrder = ProjectSteps.Order(StepSequenceDelete)
	ProjectStepMetadata            = ProjectSteps.Metadata()
	ProjectStepDisplayName         = ProjectSteps.Labels(false)
)
