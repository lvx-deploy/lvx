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
	"lvx-deploy/internal/ec2offer"
	"lvx-deploy/internal/flags"
	"lvx-deploy/internal/inferencepolicy"
	"lvx-deploy/internal/instance"
	"lvx-deploy/internal/types/plan"
)

func validateImageInstancePolicy(
	ctx context.Context,
	choice instance.Choice,
	action inferencepolicy.Action,
	component string,
	correction string,
) error {
	input := supportedInferencePolicyInput(action)
	input.Image = &inferencepolicy.Image{
		Accelerator:         choice.Accelerator,
		Architecture:        choice.Architecture,
		BuildWorkerGPUCount: imageGPUCount(choice.Type, choice.GPU),
	}
	result := inferencepolicy.Classify(input)
	if !result.UnsupportedPendingWork {
		return nil
	}
	corrections := map[inferencepolicy.Reason]string{}
	for _, reason := range []inferencepolicy.Reason{
		inferencepolicy.ReasonImageAcceleratorOutsideScope,
		inferencepolicy.ReasonImageArchitectureOutsideScope,
		inferencepolicy.ReasonImageGPUCountOutsideScope,
	} {
		corrections[reason] = correction
	}
	for _, message := range clioutput.InferencePolicyMessages(
		result,
		input,
		clioutput.InferencePolicyMessageContext{Component: component, Corrections: corrections},
	) {
		_ = clioutput.ConsoleFromContext(ctx).Message(message)
	}
	return clioutput.Displayed(fmt.Errorf("image-build instance type %q is not eligible for image builds", choice.Type))
}

func supportedInferencePolicyInput(action inferencepolicy.Action) inferencepolicy.Input {
	return inferencepolicy.Input{
		Runtime: inferencepolicy.Runtime{ID: inferencepolicy.RuntimeVLLM, Explicit: true},
		Model: inferencepolicy.Model{
			PipelineMetadataAvailable: true,
			PipelineTag:               inferencepolicy.PipelineTextGeneration,
		},
		Action: action,
	}
}

func imageGPUCount(instanceType string, gpu *plan.ImageGPU) int {
	if gpu == nil || !strings.EqualFold(strings.TrimSpace(gpu.InstanceType), strings.TrimSpace(instanceType)) {
		return 0
	}
	return gpu.Count
}

func imageInstancePolicyComponent(name, id, modelRef string) string {
	name = strings.TrimSpace(name)
	id = strings.TrimSpace(id)
	if name != "" && id != "" {
		return fmt.Sprintf("Image %s (%s)", name, id)
	}
	if name != "" {
		return "Image " + name
	}
	if id != "" {
		return "Image " + id
	}
	if modelRef = strings.TrimSpace(modelRef); modelRef != "" {
		return "Image for model " + modelRef
	}
	return "Image"
}

func imageAddInstanceCorrection(opts *ImageAddOptions) string {
	if opts == nil || strings.TrimSpace(opts.Model) == "" {
		return ""
	}
	command := "lvx image add " + strings.TrimSpace(opts.Model)
	if runtime := strings.TrimSpace(opts.Runtime); runtime != "" {
		command += " --" + flags.ServiceRuntime + " " + runtime
	}
	return command + " --" + flags.ImageInstanceType + " " + ec2offer.DefaultGPU.Type
}

func imageEditInstanceCorrection(imageID string) string {
	imageID = strings.TrimSpace(imageID)
	if imageID == "" {
		return ""
	}
	return "lvx image edit " + imageID + " --" + flags.ImageInstanceType + " " + ec2offer.DefaultGPU.Type
}
