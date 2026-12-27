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

// Package inferencepolicy classifies inference configuration against the v0.1
// release contract. It returns policy facts; user-facing wording belongs in the
// output layer.
package inferencepolicy

import "strings"

const (
	RuntimeVLLM            = "vllm"
	PipelineTextGeneration = "text-generation"
	AcceleratorNVIDIA      = "nvidia"
	ArchitectureX8664      = "x86_64"
)

// Classification is the overall v0.1 support outcome.
type Classification string

const (
	Supported              Classification = "supported"
	Unverified             Classification = "unverified"
	Unsupported            Classification = "unsupported"
	UnsupportedCleanupOnly Classification = "unsupported_cleanup_only"
)

// Action describes what the caller intends to do with the configuration.
type Action string

const (
	ActionCreate               Action = "create"
	ActionUpdate               Action = "update"
	ActionRetry                Action = "retry"
	ActionNoop                 Action = "no_op"
	ActionDelete               Action = "delete"
	ActionCancel               Action = "cancel"
	ActionProjectCascadeDelete Action = "project_cascade_delete"
)

// Reason is a stable, non-presentational policy explanation.
type Reason string

const (
	ReasonRuntimeOutsideScope               Reason = "runtime_outside_scope"
	ReasonRuntimeVersionUnverified          Reason = "runtime_version_unverified"
	ReasonPipelineMetadataRequiresExplicit  Reason = "pipeline_metadata_requires_explicit_vllm"
	ReasonPipelineMetadataUnverified        Reason = "pipeline_metadata_unverified"
	ReasonPipelineOutsideScope              Reason = "pipeline_outside_scope"
	ReasonImageAcceleratorOutsideScope      Reason = "image_accelerator_outside_scope"
	ReasonImageArchitectureOutsideScope     Reason = "image_architecture_outside_scope"
	ReasonImageGPUCountOutsideScope         Reason = "image_gpu_count_outside_scope"
	ReasonServiceAcceleratorOutsideScope    Reason = "service_accelerator_outside_scope"
	ReasonServiceArchitectureOutsideScope   Reason = "service_architecture_outside_scope"
	ReasonServiceImageArchitectureUnknown   Reason = "service_image_architecture_unknown"
	ReasonServiceImageArchitectureMismatch  Reason = "service_image_architecture_mismatch"
	ReasonServiceGPUCountOutsideScope       Reason = "service_gpu_count_outside_scope"
	ReasonServiceTensorParallelOutsideScope Reason = "service_tensor_parallel_outside_scope"
	ReasonActionUnknown                     Reason = "action_unknown"
)

// Runtime describes both the resolved runtime and how it was selected.
type Runtime struct {
	ID              string
	Version         string
	DefaultVersion  string
	Explicit        bool
	VersionExplicit bool
}

// Model describes the Hugging Face pipeline metadata used by the policy.
type Model struct {
	PipelineMetadataAvailable bool
	PipelineTag               string
	TextOnlyCompatible        bool
	MultimodalKnown           bool
}

// Image describes image-build hardware relevant to the v0.1 contract.
type Image struct {
	Accelerator         string
	Architecture        string
	BuildWorkerGPUCount int
}

// Service describes fleet hardware and its compatibility with the image.
type Service struct {
	Accelerator        string
	Architecture       string
	ImageArchitecture  string
	FleetGPUCount      int
	TensorParallelSize int
}

// Input contains the facts available at the policy call site. Image and
// Service are optional so image and service workflows can classify separately.
type Input struct {
	Runtime Runtime
	Model   Model
	Image   *Image
	Service *Service
	Action  Action
}

// Result keeps unsupported configuration separate from work that would spend
// resources on it. Unsupported cleanup and dormant unsupported values therefore do not
// become deploy blockers by themselves.
type Result struct {
	Classification         Classification
	Reasons                []Reason
	UnsupportedValues      bool
	PendingInferenceWork   bool
	CleanupWork            bool
	UnsupportedPendingWork bool
}

// Classify applies the v0.1 inference support contract to input.
func Classify(input Input) Result {
	result := Result{
		PendingInferenceWork: pendingInferenceWork(input.Action),
		CleanupWork:          cleanupWork(input.Action),
	}
	unsupported := make([]Reason, 0, 4)
	unverified := make([]Reason, 0, 2)
	actionUnknown := !knownAction(input.Action)

	if normalized(input.Runtime.ID) != RuntimeVLLM {
		unsupported = append(unsupported, ReasonRuntimeOutsideScope)
	} else {
		if input.Runtime.VersionExplicit && !sameVersion(input.Runtime.Version, input.Runtime.DefaultVersion) {
			unverified = append(unverified, ReasonRuntimeVersionUnverified)
		}
		classifyPipeline(input.Runtime, input.Model, &unsupported, &unverified)
	}
	if input.Image != nil {
		classifyImage(*input.Image, &unsupported)
	}
	if input.Service != nil {
		classifyService(*input.Service, &unsupported)
	}

	result.UnsupportedValues = len(unsupported) > 0
	result.UnsupportedPendingWork = result.UnsupportedValues && result.PendingInferenceWork
	if actionUnknown {
		result.Reasons = append(result.Reasons, ReasonActionUnknown)
	}
	result.Reasons = append(result.Reasons, unsupported...)
	result.Reasons = append(result.Reasons, unverified...)
	switch {
	case result.UnsupportedPendingWork || actionUnknown:
		result.Classification = Unsupported
	case result.UnsupportedValues:
		result.Classification = UnsupportedCleanupOnly
	case len(unverified) > 0:
		result.Classification = Unverified
	default:
		result.Classification = Supported
	}
	return result
}

func classifyPipeline(runtime Runtime, model Model, unsupported, unverified *[]Reason) {
	tag := normalized(model.PipelineTag)
	if model.TextOnlyCompatible {
		return
	}
	if model.MultimodalKnown {
		*unsupported = append(*unsupported, ReasonPipelineOutsideScope)
		return
	}
	if !model.PipelineMetadataAvailable || tag == "" {
		if runtime.Explicit {
			*unverified = append(*unverified, ReasonPipelineMetadataUnverified)
		} else {
			*unsupported = append(*unsupported, ReasonPipelineMetadataRequiresExplicit)
		}
		return
	}
	if tag != PipelineTextGeneration {
		*unsupported = append(*unsupported, ReasonPipelineOutsideScope)
	}
}

func classifyImage(image Image, unsupported *[]Reason) {
	if normalized(image.Accelerator) != AcceleratorNVIDIA {
		*unsupported = append(*unsupported, ReasonImageAcceleratorOutsideScope)
	}
	if normalized(image.Architecture) != ArchitectureX8664 {
		*unsupported = append(*unsupported, ReasonImageArchitectureOutsideScope)
	}
	if image.BuildWorkerGPUCount != 1 {
		*unsupported = append(*unsupported, ReasonImageGPUCountOutsideScope)
	}
}

func classifyService(service Service, unsupported *[]Reason) {
	if normalized(service.Accelerator) != AcceleratorNVIDIA {
		*unsupported = append(*unsupported, ReasonServiceAcceleratorOutsideScope)
	}
	arch := normalized(service.Architecture)
	imageArch := normalized(service.ImageArchitecture)
	if arch != ArchitectureX8664 {
		*unsupported = append(*unsupported, ReasonServiceArchitectureOutsideScope)
	}
	if imageArch == "" {
		*unsupported = append(*unsupported, ReasonServiceImageArchitectureUnknown)
	} else if arch != imageArch {
		*unsupported = append(*unsupported, ReasonServiceImageArchitectureMismatch)
	}
	if service.FleetGPUCount != 1 {
		*unsupported = append(*unsupported, ReasonServiceGPUCountOutsideScope)
	}
	tensorParallelSize := service.TensorParallelSize
	if tensorParallelSize < 1 {
		tensorParallelSize = 1
	}
	if tensorParallelSize != 1 {
		*unsupported = append(*unsupported, ReasonServiceTensorParallelOutsideScope)
	}
}

func pendingInferenceWork(action Action) bool {
	return action == ActionCreate || action == ActionUpdate || action == ActionRetry
}

func cleanupWork(action Action) bool {
	return action == ActionDelete || action == ActionCancel || action == ActionProjectCascadeDelete
}

func knownAction(action Action) bool {
	return pendingInferenceWork(action) || cleanupWork(action) || action == ActionNoop
}

func normalized(value string) string {
	return strings.ToLower(strings.TrimSpace(value))
}

func sameVersion(version, defaultVersion string) bool {
	version = strings.TrimPrefix(normalized(version), "v")
	defaultVersion = strings.TrimPrefix(normalized(defaultVersion), "v")
	return version != "" && defaultVersion != "" && version == defaultVersion
}
