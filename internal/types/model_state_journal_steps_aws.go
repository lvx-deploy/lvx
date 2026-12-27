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
// Canonical Step Keys - Model Delete
// --------------------

const (
	StepAWSModelDeleteStart    = "aws.model.delete.start"
	StepAWSModelDeleteComplete = "aws.model.delete.complete"

	StepAWSModelS3Delete = "aws.model.s3.delete"
)

// AWSModelDeleteStepOrder defines the canonical delete order for models.
// ModelSteps is the canonical owner of journal metadata and operation order.
var ModelSteps = newStepCatalog([]StepDescriptor{
	{Key: StepAWSModelDeleteStart, Name: "Start model deletion", Meta: StepMeta{Group: StepGroupLifecycle, Order: 1, Visible: false}, Phase: StepPhaseLifecycle, Placements: []StepPlacement{{Sequence: StepSequenceDelete, Position: 1}}},
	{Key: StepAWSModelS3Delete, Name: "Delete staged artifacts from S3", Meta: StepMeta{Group: "s3", Order: 1, Visible: true}, Phase: StepPhaseDelete, Placements: []StepPlacement{{Sequence: StepSequenceDelete, Position: 2}}},
	{Key: StepAWSModelDeleteComplete, Name: "Complete model deletion", Meta: StepMeta{Group: StepGroupLifecycle, Order: 999, Visible: false}, Phase: StepPhaseLifecycle, Placements: []StepPlacement{{Sequence: StepSequenceDelete, Position: 3}}},
})

var (
	AWSModelDeleteStepOrder = ModelSteps.Order(StepSequenceDelete)
	ModelStepMetadata       = ModelSteps.Metadata()
	ModelStepDisplayName    = ModelSteps.Labels(false)
)
