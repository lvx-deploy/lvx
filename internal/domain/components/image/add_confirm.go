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

package image

import (
	"fmt"
	"strings"

	"lvx-deploy/internal/clioutput"
	"lvx-deploy/internal/flags"
	"lvx-deploy/internal/inferencepolicy"
	"lvx-deploy/internal/instance"
	"lvx-deploy/internal/instancepolicy"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/plan"
)

const (
	gibibyte                  = 1024 * 1024 * 1024
	largeModelWarnThreshold   = 50 * gibibyte
	largeModelStrongThreshold = 150 * gibibyte

	addImageToPlanConfirmQuestion  = "Continue with adding this image to the plan?"
	editImageInPlanConfirmQuestion = "Continue with updating this image in the plan?"
)

// AddConfirmPrompts returns confirmation prompts for image add operations that
// may incur expensive downloads or a poor model/instance pairing. Pipeline scope
// is enforced before confirmation and cannot be overridden.
func (h *Handler) AddConfirmPrompts(project *types.Project, img plan.Image, opts *ImageAddOptions) []clioutput.ConfirmDialog {
	var offerings instancepolicy.Snapshot
	if opts != nil {
		offerings = opts.instanceOfferings
	}
	var dialogs []clioutput.ConfirmDialog
	if img.Resolved != nil {
		dialogs = imageConfirmDialogs(project, img, addImageToPlanConfirmQuestion, offerings)
	}
	return appendInstanceJumpConfirm(dialogs, opts)
}

func appendInstanceJumpConfirm(dialogs []clioutput.ConfirmDialog, addOpts *ImageAddOptions) []clioutput.ConfirmDialog {
	if addOpts == nil || strings.TrimSpace(addOpts.instanceJumpSection) == "" {
		return dialogs
	}
	if len(dialogs) == 0 {
		return []clioutput.ConfirmDialog{{WarningSections: []string{addOpts.instanceJumpSection}, Question: addImageToPlanConfirmQuestion, Strict: true, StrictSkip: addOpts.instanceJumpSkip}}
	}
	dialogs[0].WarningSections = append(dialogs[0].WarningSections, addOpts.instanceJumpSection)
	dialogs[0].Strict = true
	dialogs[0].StrictSkip = addOpts.instanceJumpSkip
	return dialogs
}

func imageConfirmDialogs(project *types.Project, img plan.Image, question string, offerings instancepolicy.Snapshot) []clioutput.ConfirmDialog {
	sections := imagePlanChangeConfirmSections(project, img, offerings)
	if len(sections) == 0 {
		return nil
	}
	return []clioutput.ConfirmDialog{{
		WarningSections: sections,
		Question:        question,
	}}
}

func imagePlanChangeConfirmSections(project *types.Project, img plan.Image, offerings instancepolicy.Snapshot) []string {
	var sections []string
	if section, ok := largeModelDownloadConfirmSection(project, img); ok {
		sections = append(sections, section)
	}
	if section, ok := instance.ImageHardCapacityConfirmSection(img, offerings, flags.ImageInstanceType); ok {
		sections = append(sections, section)
	}
	return sections
}

// BuildFailureHint returns pipeline context for a failed image build health check.
func BuildFailureHint(img plan.Image) common.ImageBuildFailureHint {
	if img.Resolved == nil {
		return common.ImageBuildFailureHint{}
	}
	if imagePipelineTag(img) == "" {
		return common.ImageBuildFailureHint{}
	}
	message, outsideScope := pipelineScopeMessage(img)
	note := ""
	if outsideScope {
		note = strings.Join(strings.Fields(message.Details), " ")
	}
	return common.ImageBuildFailureHint{Resolved: true, Note: note}
}

func imagePipelineTag(img plan.Image) string {
	hf := img.Resolved.Model.Source.HuggingFace
	if hf == nil {
		return ""
	}
	return strings.TrimSpace(hf.PipelineTag)
}

func pipelineScopeMessage(img plan.Image) (clioutput.Message, bool) {
	if img.Resolved == nil {
		return clioutput.Message{}, false
	}
	tag := imagePipelineTag(img)
	if tag == "" {
		return clioutput.Message{}, false
	}
	input := inferencepolicy.Input{
		Runtime: inferencepolicy.Runtime{
			ID:       string(img.Resolved.Runtime.Type),
			Explicit: true,
		},
		Model: inferencepolicy.Model{
			PipelineMetadataAvailable: true,
			PipelineTag:               tag,
			TextOnlyCompatible:        img.Resolved.TextOnly && inferencepolicy.TextOnlyIntegration(img.Resolved.Model.Source, string(img.Resolved.Runtime.Type), img.Resolved.Runtime.Tag),
			MultimodalKnown:           inferencepolicy.KnownMultimodal(img.Resolved.Model.Source),
		},
		Action: inferencepolicy.ActionCreate,
	}
	result := inferencepolicy.Classify(input)
	component := "Model"
	if ref := displayModelRef(img.Resolved.Model); ref != "" {
		component += " " + ref
	}
	for _, message := range clioutput.InferencePolicyMessages(
		result,
		input,
		clioutput.InferencePolicyMessageContext{Component: component},
	) {
		if message.Code == clioutput.ErrorInferencePipelineOutsideScope {
			return message, true
		}
	}
	return clioutput.Message{}, false
}

func needsHFDirectAcquisition(project *types.Project, img plan.Image) bool {
	if img.Resolved == nil {
		return false
	}
	contentKey := img.Resolved.Model.Source.BuildContentKey()
	if contentKey == "" {
		return false
	}
	return !modelReadyByContentKey(project, contentKey)
}

func displayModelRef(model plan.ImageModelSnapshot) string {
	if ref := model.Ref; ref != "" {
		return ref
	}
	return model.Source.HFRepoID()
}

func formatStorageSize(bytes int64) string {
	if bytes >= gibibyte {
		return fmt.Sprintf("%.1f GB", float64(bytes)/float64(gibibyte))
	}
	const mebibyte = 1024 * 1024
	if bytes >= mebibyte {
		return fmt.Sprintf("%.1f MB", float64(bytes)/float64(mebibyte))
	}
	return fmt.Sprintf("%d B", bytes)
}

func largeModelDownloadConfirmSection(project *types.Project, img plan.Image) (string, bool) {
	if !needsHFDirectAcquisition(project, img) {
		return "", false
	}
	size := img.Resolved.Model.Source.HFUsedStorageBytes()
	if size < largeModelWarnThreshold {
		return "", false
	}
	ref := displayModelRef(img.Resolved.Model)
	sizeLabel := formatStorageSize(size)
	if size >= largeModelStrongThreshold {
		return veryLargeModelDownloadWarningBody(ref, sizeLabel), true
	}
	return largeModelDownloadWarningBody(ref, sizeLabel), true
}

func largeModelDownloadWarningBody(modelRef, sizeLabel string) string {
	return fmt.Sprintf(
		"Model %s is %s.\n\n"+
			"Large models can significantly increase image build time when downloaded directly from Hugging Face.\n\n"+
			"For faster and more reliable builds you can optionally pre-stage the model in project storage:\n\n"+
			"   lvx model add %s\n\n"+
			"Pre-staged models are more easily reusable across images and avoid re-downloading on rebuild.",
		modelRef, sizeLabel, modelRef,
	)
}

func veryLargeModelDownloadWarningBody(modelRef, sizeLabel string) string {
	return fmt.Sprintf(
		"Model %s is %s.\n\n"+
			"This is a very large model. Downloading it during image build may add significant time and make retries more expensive.\n\n"+
			"For faster and more reliable builds consider pre-staging the model first:\n\n"+
			"   lvx model add %s",
		modelRef, sizeLabel, modelRef,
	)
}
