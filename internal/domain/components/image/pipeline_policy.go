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
	"context"
	"fmt"
	"strings"

	"lvx-deploy/internal/clioutput"
	"lvx-deploy/internal/inferencepolicy"
	"lvx-deploy/internal/types/plan"
)

func validateModelPipelinePolicy(
	ctx context.Context,
	model plan.ImageModelSnapshot,
	runtimeExplicit bool,
	runtime plan.RuntimeResolution,
	action inferencepolicy.Action,
	correction string,
) error {
	input, result := classifyModelPipeline(model, runtimeExplicit, runtime, action)
	if !result.UnsupportedPendingWork {
		return nil
	}
	messages := clioutput.InferencePolicyMessages(
		result,
		input,
		clioutput.InferencePolicyMessageContext{
			Component: pipelinePolicyComponent(model),
			Corrections: map[inferencepolicy.Reason]string{
				inferencepolicy.ReasonPipelineMetadataRequiresExplicit: correction,
			},
		},
	)
	presenter := clioutput.ConsoleFromContext(ctx)
	for _, message := range messages {
		_ = presenter.Message(message)
	}
	return clioutput.Displayed(fmt.Errorf("model pipeline is not supported for inference images"))
}

func modelPipelinePolicyNotices(img plan.Image, runtimeExplicit bool, action inferencepolicy.Action) []clioutput.Message {
	if img.Resolved == nil {
		return nil
	}
	input, result := classifyModelPipeline(img.Resolved.Model, runtimeExplicit, runtimeResolutionFromSnapshot(img.Resolved.Runtime), action)
	if result.Classification != inferencepolicy.Unverified {
		return nil
	}
	var notices []clioutput.Message
	for _, message := range clioutput.InferencePolicyMessages(
		result,
		input,
		clioutput.InferencePolicyMessageContext{Component: pipelinePolicyComponent(img.Resolved.Model)},
	) {
		if message.Code == clioutput.WarnInferencePipelineMetadataUnverified {
			notices = append(notices, message)
		}
	}
	return notices
}

func classifyModelPipeline(model plan.ImageModelSnapshot, runtimeExplicit bool, runtime plan.RuntimeResolution, action inferencepolicy.Action) (inferencepolicy.Input, inferencepolicy.Result) {
	tag := ""
	if model.Source.HuggingFace != nil {
		tag = strings.TrimSpace(model.Source.HuggingFace.PipelineTag)
	}
	input := inferencepolicy.Input{
		Runtime: inferencepolicy.Runtime{
			ID:       inferencepolicy.RuntimeVLLM,
			Explicit: runtimeExplicit,
		},
		Model: inferencepolicy.Model{
			PipelineMetadataAvailable: tag != "",
			PipelineTag:               tag,
			TextOnlyCompatible:        inferencepolicy.TextOnlyIntegration(model.Source, string(runtime.Runtime), runtime.Tag),
			MultimodalKnown:           inferencepolicy.KnownMultimodal(model.Source),
		},
		Action: action,
	}
	return input, inferencepolicy.Classify(input)
}

func imageModelSnapshot(model *plan.Model) (plan.ImageModelSnapshot, bool) {
	if model == nil || model.Resolved == nil {
		return plan.ImageModelSnapshot{}, false
	}
	return plan.ImageModelSnapshot{Source: model.Resolved.Source, Ref: model.Ref}, true
}

func pipelinePolicyComponent(model plan.ImageModelSnapshot) string {
	if ref := displayModelRef(model); strings.TrimSpace(ref) != "" {
		return "Model " + ref
	}
	return "Model"
}

func addPipelineCorrection(modelRef string) string {
	modelRef = strings.TrimSpace(modelRef)
	if modelRef == "" {
		return ""
	}
	return "lvx image add " + modelRef + " --runtime vllm"
}

func editPipelineCorrection(imageID string, opts *ImageEditOptions) string {
	imageID = strings.TrimSpace(imageID)
	if imageID == "" {
		return ""
	}
	command := "lvx image edit " + imageID
	if opts != nil && opts.ModelSet && strings.TrimSpace(opts.Model) != "" {
		command += " --model " + strings.TrimSpace(opts.Model)
	}
	return command + " --runtime vllm"
}
