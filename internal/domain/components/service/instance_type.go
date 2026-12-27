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
	"strings"

	"lvx-deploy/internal/clioutput"
	"lvx-deploy/internal/ec2offer"
	"lvx-deploy/internal/flags"
	"lvx-deploy/internal/inferencepolicy"
	"lvx-deploy/internal/instance"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/plan"
)

const deployedInstanceTypeChangeMsg = "instance type of a deployed service cannot be changed; add a new service and run lvx endpoint edit <endpoint> --service <new-service>"

// validateFleetInstanceForImage checks that a resolved service fleet type can run the image.
func validateFleetInstanceForImage(
	ctx context.Context,
	img *plan.Image,
	choice instance.Choice,
	action inferencepolicy.Action,
	component string,
	correction string,
) error {
	if img == nil || img.Resolved == nil {
		return fmt.Errorf("image has no resolved metadata")
	}
	imgArch := strings.TrimSpace(img.Resolved.Architecture)
	input := inferencepolicy.Input{
		Runtime: inferencepolicy.Runtime{ID: inferencepolicy.RuntimeVLLM, Explicit: true},
		Model: inferencepolicy.Model{
			PipelineMetadataAvailable: true,
			PipelineTag:               inferencepolicy.PipelineTextGeneration,
		},
		Service: &inferencepolicy.Service{
			Accelerator:       choice.Accelerator,
			Architecture:      strings.TrimSpace(choice.Architecture),
			ImageArchitecture: imgArch,
			FleetGPUCount:     serviceInstanceGPUCount(choice.Type, choice.GPU),
		},
		Image: &inferencepolicy.Image{
			Accelerator:         strings.TrimSpace(img.Resolved.Accelerator),
			Architecture:        imgArch,
			BuildWorkerGPUCount: serviceInstanceGPUCount(img.InstanceType, img.Resolved.GPU),
		},
		Action: action,
	}
	result := inferencepolicy.Classify(input)
	if !result.UnsupportedPendingWork {
		return nil
	}
	corrections := map[inferencepolicy.Reason]string{}
	for _, reason := range []inferencepolicy.Reason{
		inferencepolicy.ReasonServiceAcceleratorOutsideScope,
		inferencepolicy.ReasonServiceArchitectureOutsideScope,
		inferencepolicy.ReasonServiceImageArchitectureUnknown,
		inferencepolicy.ReasonServiceImageArchitectureMismatch,
		inferencepolicy.ReasonServiceGPUCountOutsideScope,
	} {
		corrections[reason] = correction
	}
	imageCorrection := serviceLinkedImageCorrection(img.ID)
	for _, reason := range []inferencepolicy.Reason{
		inferencepolicy.ReasonImageAcceleratorOutsideScope,
		inferencepolicy.ReasonImageArchitectureOutsideScope,
		inferencepolicy.ReasonImageGPUCountOutsideScope,
	} {
		corrections[reason] = imageCorrection
	}
	for _, message := range clioutput.InferencePolicyMessages(
		result,
		input,
		clioutput.InferencePolicyMessageContext{Component: component, Corrections: corrections},
	) {
		_ = clioutput.ConsoleFromContext(ctx).Message(message)
	}
	return clioutput.Displayed(fmt.Errorf("service instance type %q is not eligible for services", choice.Type))
}

func serviceInstanceGPUCount(instanceType string, gpu *plan.ImageGPU) int {
	if gpu == nil || !strings.EqualFold(strings.TrimSpace(gpu.InstanceType), strings.TrimSpace(instanceType)) {
		return 0
	}
	return gpu.Count
}

func serviceInstancePolicyComponent(name, id, imageRef string) string {
	name = strings.TrimSpace(name)
	id = strings.TrimSpace(id)
	if name != "" && id != "" {
		return fmt.Sprintf("Service %s (%s)", name, id)
	}
	if name != "" {
		return "Service " + name
	}
	if id != "" {
		return "Service " + id
	}
	if imageRef = strings.TrimSpace(imageRef); imageRef != "" {
		return "Service for image " + imageRef
	}
	return "Service"
}

func serviceAddInstanceCorrection(imageRef string) string {
	imageRef = strings.TrimSpace(imageRef)
	if imageRef == "" {
		return ""
	}
	return "lvx service add " + imageRef + " --" + flags.ServiceInstanceType + " " + ec2offer.DefaultGPU.Type
}

func serviceEditInstanceCorrection(serviceID string) string {
	serviceID = strings.TrimSpace(serviceID)
	if serviceID == "" {
		return ""
	}
	return "lvx service edit " + serviceID + " --" + flags.ServiceInstanceType + " " + ec2offer.DefaultGPU.Type
}

func serviceLinkedImageCorrection(imageID string) string {
	imageID = strings.TrimSpace(imageID)
	if imageID == "" {
		return ""
	}
	return "lvx image edit " + imageID + " --" + flags.ImageInstanceType + " " + ec2offer.DefaultGPU.Type
}

func fleetChoiceFromPlan(ctx context.Context, project *types.Project, instanceType string, gpu *plan.ImageGPU) (instance.Choice, error) {
	instanceType = strings.TrimSpace(instanceType)
	if instanceType == "" {
		return instance.Choice{}, fmt.Errorf("service has no instance type")
	}
	choice, err := instance.ResolveService(ctx, project, instanceType)
	if err != nil {
		return instance.Choice{}, err
	}
	if gpu != nil {
		choice.GPU = gpu
	}
	return choice, nil
}
