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

package clioutput

import (
	"fmt"
	"strconv"
	"strings"

	"lvx-deploy/internal/inferencepolicy"
)

// InferencePolicyMessageContext supplies presentation-only context. Commands
// omit surrounding backticks; the output layer applies consistent formatting.
type InferencePolicyMessageContext struct {
	Component       string
	Corrections     map[inferencepolicy.Reason]string
	CleanupCommands []string
}

// InferencePolicyMessages converts a structured policy result into catalog
// messages. Multiple instance reasons are collapsed into one image and one
// service message to keep plan and command output concise.
func InferencePolicyMessages(
	result inferencepolicy.Result,
	input inferencepolicy.Input,
	ctx InferencePolicyMessageContext,
) []Message {
	component := strings.TrimSpace(ctx.Component)
	if component == "" {
		component = "The affected component"
	}
	if result.Classification == inferencepolicy.UnsupportedCleanupOnly {
		msg := DefaultMessageRegistry.Get(InfoInferenceUnsupportedCleanupOnly, component)
		return []Message{withCleanupCommands(msg, ctx.CleanupCommands)}
	}

	var messages []Message
	var imageIssues, serviceIssues []string
	for _, reason := range result.Reasons {
		switch reason {
		case inferencepolicy.ReasonImageAcceleratorOutsideScope:
			imageIssues = append(imageIssues, "accelerator "+displayValue(input.Image, func(v *inferencepolicy.Image) string { return v.Accelerator }))
		case inferencepolicy.ReasonImageArchitectureOutsideScope:
			imageIssues = append(imageIssues, "architecture "+displayValue(input.Image, func(v *inferencepolicy.Image) string { return v.Architecture }))
		case inferencepolicy.ReasonImageGPUCountOutsideScope:
			imageIssues = append(imageIssues, imageGPUCount(input.Image))
		case inferencepolicy.ReasonServiceAcceleratorOutsideScope:
			serviceIssues = append(serviceIssues, "accelerator "+displayValue(input.Service, func(v *inferencepolicy.Service) string { return v.Accelerator }))
		case inferencepolicy.ReasonServiceArchitectureOutsideScope:
			serviceIssues = append(serviceIssues, "architecture "+displayValue(input.Service, func(v *inferencepolicy.Service) string { return v.Architecture }))
		case inferencepolicy.ReasonServiceImageArchitectureUnknown:
			serviceIssues = append(serviceIssues, "image architecture is unknown")
		case inferencepolicy.ReasonServiceImageArchitectureMismatch:
			serviceIssues = append(serviceIssues, serviceArchitectureMismatch(input.Service))
		case inferencepolicy.ReasonServiceGPUCountOutsideScope:
			serviceIssues = append(serviceIssues, serviceGPUCount(input.Service))
		case inferencepolicy.ReasonServiceTensorParallelOutsideScope:
			serviceIssues = append(serviceIssues, serviceTensorParallelSize(input.Service))
		default:
			if msg, ok := inferencePolicyReasonMessage(reason, input, component); ok {
				messages = append(messages, withPolicyCommand(msg, ctx.Corrections[reason]))
			}
		}
	}
	if len(imageIssues) > 0 {
		msg := DefaultMessageRegistry.Get(ErrorInferenceImageInstance, component, strings.Join(imageIssues, "; "))
		messages = append(messages, withPolicyCommand(msg, firstCorrection(ctx.Corrections,
			inferencepolicy.ReasonImageAcceleratorOutsideScope,
			inferencepolicy.ReasonImageArchitectureOutsideScope,
			inferencepolicy.ReasonImageGPUCountOutsideScope,
		)))
	}
	if len(serviceIssues) > 0 {
		msg := DefaultMessageRegistry.Get(ErrorInferenceServiceInstance, component, strings.Join(serviceIssues, "; "))
		messages = append(messages, withPolicyCommand(msg, firstCorrection(ctx.Corrections,
			inferencepolicy.ReasonServiceAcceleratorOutsideScope,
			inferencepolicy.ReasonServiceArchitectureOutsideScope,
			inferencepolicy.ReasonServiceImageArchitectureUnknown,
			inferencepolicy.ReasonServiceImageArchitectureMismatch,
			inferencepolicy.ReasonServiceGPUCountOutsideScope,
			inferencepolicy.ReasonServiceTensorParallelOutsideScope,
		)))
	}
	return messages
}

func inferencePolicyReasonMessage(reason inferencepolicy.Reason, input inferencepolicy.Input, component string) (Message, bool) {
	switch reason {
	case inferencepolicy.ReasonRuntimeOutsideScope:
		return DefaultMessageRegistry.Get(ErrorInferenceRuntimeOutsideScope, component, printable(input.Runtime.ID)), true
	case inferencepolicy.ReasonPipelineOutsideScope:
		if input.Model.MultimodalKnown {
			return ErrorMessage(ErrorInferencePipelineOutsideScope, "Text-serving Integration Unavailable", component+" requires a compatible text-only integration. Check the model configuration and select "+FormatRuntimeResolveLabel("vllm")+" for the currently recognized combinations."), true
		}
		return DefaultMessageRegistry.Get(ErrorInferencePipelineOutsideScope, component, printable(input.Model.PipelineTag)), true
	case inferencepolicy.ReasonPipelineMetadataRequiresExplicit:
		return DefaultMessageRegistry.Get(ErrorInferencePipelineMetadata, component), true
	case inferencepolicy.ReasonPipelineMetadataUnverified:
		return DefaultMessageRegistry.Get(WarnInferencePipelineMetadataUnverified, component), true
	case inferencepolicy.ReasonRuntimeVersionUnverified:
		return DefaultMessageRegistry.Get(
			WarnInferenceRuntimeVersionUnverified,
			component,
			printable(input.Runtime.Version),
			printable(input.Runtime.DefaultVersion),
		), true
	case inferencepolicy.ReasonActionUnknown:
		return DefaultMessageRegistry.Get(ErrorInferenceActionUnknown, component), true
	default:
		return Message{}, false
	}
}

func withPolicyCommand(message Message, command string) Message {
	command = strings.TrimSpace(command)
	if command != "" {
		message.Details = DetailLines(message.Details, fmt.Sprintf("Run `%s`", command))
	}
	return message
}

func withCleanupCommands(message Message, commands []string) Message {
	var quoted []string
	for _, command := range commands {
		if command = strings.TrimSpace(command); command != "" {
			quoted = append(quoted, "`"+command+"`")
		}
	}
	if len(quoted) > 0 {
		message.Details = DetailLines(message.Details, "Available cleanup: run "+strings.Join(quoted, " or "))
	}
	return message
}

func firstCorrection(commands map[inferencepolicy.Reason]string, reasons ...inferencepolicy.Reason) string {
	for _, reason := range reasons {
		if command := strings.TrimSpace(commands[reason]); command != "" {
			return command
		}
	}
	return ""
}

func printable(value string) string {
	if value = strings.TrimSpace(value); value != "" {
		return value
	}
	return "unknown"
}

func displayValue[T any](value *T, field func(*T) string) string {
	if value == nil {
		return "unknown"
	}
	return printable(field(value))
}

func imageGPUCount(image *inferencepolicy.Image) string {
	if image == nil {
		return "unknown image-build GPU count"
	}
	return strconv.Itoa(image.BuildWorkerGPUCount) + " image-build GPUs"
}

func serviceGPUCount(service *inferencepolicy.Service) string {
	if service == nil {
		return "unknown service GPU count"
	}
	return strconv.Itoa(service.FleetGPUCount) + " service GPUs"
}

func serviceTensorParallelSize(service *inferencepolicy.Service) string {
	if service == nil {
		return "unknown tensor parallel size"
	}
	return "tensor parallel size " + strconv.Itoa(service.TensorParallelSize)
}

func serviceArchitectureMismatch(service *inferencepolicy.Service) string {
	if service == nil {
		return "service and image architectures do not match"
	}
	return fmt.Sprintf(
		"service architecture %s does not match image architecture %s",
		printable(service.Architecture),
		printable(service.ImageArchitecture),
	)
}
