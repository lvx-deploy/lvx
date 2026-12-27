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
// Canonical Step Keys - Key Deployment
// --------------------

const (
	StepAWSKeyDeployStart    = "aws.key.deploy.start"
	StepAWSKeyDeployComplete = "aws.key.deploy.complete"

	StepAWSKeyVerifyEndpoint = "aws.key.verify_endpoint"
	StepAWSKeySecretEnsure   = "aws.key.secret.ensure"
	StepAWSKeySecretRotate   = "aws.key.secret.rotate"

	StepAWSKeyDeleteStart    = "aws.key.delete.start"
	StepAWSKeyDeleteComplete = "aws.key.delete.complete"

	StepAWSKeySecretDelete = "aws.key.secret.delete"
)

// AWSKeyDeployStepOrder defines the canonical deploy order for API keys.
// KeySteps is the canonical owner of journal metadata and operation order.
var KeySteps = newStepCatalog([]StepDescriptor{
	{Key: StepAWSKeyDeployStart, Name: "Start key deployment", Meta: StepMeta{Group: StepGroupLifecycle, Order: 1, Visible: false}, Phase: StepPhaseLifecycle, Placements: []StepPlacement{{Sequence: StepSequenceDeploy, Position: 1}, {Sequence: StepSequenceRotate, Position: 1}}},
	{Key: StepAWSKeyVerifyEndpoint, Name: "Verify linked endpoint is ACTIVE", Meta: StepMeta{Group: "secret", Order: 1, Visible: true}, Phase: StepPhaseProvision, Placements: []StepPlacement{{Sequence: StepSequenceDeploy, Position: 2}, {Sequence: StepSequenceRotate, Position: 2}}},
	{Key: StepAWSKeySecretEnsure, Name: "Store API key in Secrets Manager", Meta: StepMeta{Group: "secret", Order: 2, Visible: true}, Phase: StepPhaseProvision, Placements: []StepPlacement{{Sequence: StepSequenceDeploy, Position: 3}}},
	{Key: StepAWSKeyDeployComplete, Name: "Complete key deployment", Meta: StepMeta{Group: StepGroupLifecycle, Order: 999, Visible: false}, Phase: StepPhaseLifecycle, Placements: []StepPlacement{{Sequence: StepSequenceDeploy, Position: 4}, {Sequence: StepSequenceRotate, Position: 4}}},
	{Key: StepAWSKeyDeleteStart, Name: "Start key deletion", Meta: StepMeta{Group: StepGroupLifecycle, Order: 1, Visible: false}, Phase: StepPhaseLifecycle, Placements: []StepPlacement{{Sequence: StepSequenceDelete, Position: 1}}},
	{Key: StepAWSKeySecretDelete, Name: "Delete API key secret", Meta: StepMeta{Group: "secret", Order: 1, Visible: true}, Phase: StepPhaseDelete, Placements: []StepPlacement{{Sequence: StepSequenceDelete, Position: 2}}},
	{Key: StepAWSKeyDeleteComplete, Name: "Complete key deletion", Meta: StepMeta{Group: StepGroupLifecycle, Order: 999, Visible: false}, Phase: StepPhaseLifecycle, Placements: []StepPlacement{{Sequence: StepSequenceDelete, Position: 3}}},
	{Key: StepAWSKeySecretRotate, Name: "Rotate API key in Secrets Manager", Meta: StepMeta{Group: "secret", Order: 2, Visible: true}, Phase: StepPhaseProvision, Placements: []StepPlacement{{Sequence: StepSequenceRotate, Position: 3}}},
})

var (
	AWSKeyDeployStepOrder = KeySteps.Order(StepSequenceDeploy)
	AWSKeyDeleteStepOrder = KeySteps.Order(StepSequenceDelete)
	KeyStepMetadata       = KeySteps.Metadata()
	KeyStepDisplayName    = KeySteps.Labels(false)
)

// Resource keys for key journal breadcrumbs.
const (
	ResourceKeyKeySecret = "aws.key.secret"
)
