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
// Canonical Step Keys - Image Delete
// --------------------

const (
	StepAWSImageDeleteStart    = "aws.image.delete.start"
	StepAWSImageDeleteComplete = "aws.image.delete.complete"

	StepAWSImageDeregisterAMI = "aws.image.ami.deregister"
	StepAWSImageS3Purge       = "aws.image.s3.purge"
)

// AWSImageDeleteStepOrder defines the canonical delete order for images.
// ImageSteps is the canonical owner of journal metadata and operation order.
var ImageSteps = newStepCatalog([]StepDescriptor{
	{Key: StepAWSImageDeleteStart, Name: "Start image deletion", Meta: StepMeta{Group: StepGroupLifecycle, Order: 1, Visible: false}, Phase: StepPhaseLifecycle, Placements: []StepPlacement{{Sequence: StepSequenceDelete, Position: 1}}},
	{Key: StepAWSImageDeregisterAMI, Name: "Deregister built launch image", Meta: StepMeta{Group: "ami", Order: 1, Visible: true}, Phase: StepPhaseDelete, Placements: []StepPlacement{{Sequence: StepSequenceDelete, Position: 2}}},
	{Key: StepAWSImageS3Purge, Name: "Purge build artifacts from S3", Meta: StepMeta{Group: "s3", Order: 1, Visible: true}, Phase: StepPhaseDelete, Placements: []StepPlacement{{Sequence: StepSequenceDelete, Position: 3}}},
	{Key: StepAWSImageDeleteComplete, Name: "Complete image deletion", Meta: StepMeta{Group: StepGroupLifecycle, Order: 999, Visible: false}, Phase: StepPhaseLifecycle, Placements: []StepPlacement{{Sequence: StepSequenceDelete, Position: 4}}},
})

var (
	AWSImageDeleteStepOrder = ImageSteps.Order(StepSequenceDelete)
	ImageStepMetadata       = ImageSteps.Metadata()
	ImageStepDisplayName    = ImageSteps.Labels(false)
)
