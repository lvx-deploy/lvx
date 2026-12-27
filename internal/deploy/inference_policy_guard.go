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

package deploy

import (
	"fmt"
	"slices"
	"strings"

	"lvx-deploy/internal/catalog"
	"lvx-deploy/internal/ec2offer"
	"lvx-deploy/internal/flags"
	"lvx-deploy/internal/inferencepolicy"
	"lvx-deploy/internal/planner"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/validation"
)

// InferencePolicyViolation describes pending deploy work that cannot run under
// the v0.1 inference contract. Dormant and cleanup-only unsupported components are
// intentionally absent from this type.
type InferencePolicyViolation struct {
	ComponentKind common.ComponentKind
	ComponentID   string
	ComponentName string
	Input         inferencepolicy.Input
	Result        inferencepolicy.Result
}

// ComponentLabel returns the user-facing component identity used by policy messages.
func (v InferencePolicyViolation) ComponentLabel() string {
	kind := string(v.ComponentKind)
	if kind != "" {
		kind = strings.ToUpper(kind[:1]) + kind[1:]
	} else {
		kind = "Component"
	}
	identity := strings.TrimSpace(v.ComponentID)
	if name := strings.TrimSpace(v.ComponentName); name != "" {
		identity = name
		if v.ComponentID != "" {
			identity += " (" + v.ComponentID + ")"
		}
	}
	if identity == "" {
		return kind
	}
	return kind + " " + identity
}

// CleanupCommand returns a safe plan command that remains available for the
// unsupported component. It never suggests rewriting plan/state YAML or swapping runtimes.
func (v InferencePolicyViolation) CleanupCommand() string {
	if strings.TrimSpace(v.ComponentID) == "" {
		return ""
	}
	switch v.ComponentKind {
	case common.ComponentKindImage:
		return "lvx image delete " + v.ComponentID + " --cascade"
	case common.ComponentKindService:
		return "lvx service delete " + v.ComponentID + " --cascade"
	default:
		return ""
	}
}

// CorrectionCommand returns a safe command for the specific policy reason.
// Create-only instance plans can be edited in place; retries and updates retain
// the cleanup path because deployed image/service instance is immutable.
func (v InferencePolicyViolation) CorrectionCommand(reason inferencepolicy.Reason) string {
	if reason == inferencepolicy.ReasonRuntimeOutsideScope {
		return v.CleanupCommand()
	}
	if v.Input.Action != inferencepolicy.ActionCreate || strings.TrimSpace(v.ComponentID) == "" {
		return v.CleanupCommand()
	}
	switch reason {
	case inferencepolicy.ReasonImageAcceleratorOutsideScope,
		inferencepolicy.ReasonImageArchitectureOutsideScope,
		inferencepolicy.ReasonImageGPUCountOutsideScope:
		if v.ComponentKind == common.ComponentKindImage {
			return "lvx image edit " + v.ComponentID + " --" + flags.ImageInstanceType + " " + ec2offer.DefaultGPU.Type
		}
	case inferencepolicy.ReasonServiceAcceleratorOutsideScope,
		inferencepolicy.ReasonServiceArchitectureOutsideScope,
		inferencepolicy.ReasonServiceImageArchitectureUnknown,
		inferencepolicy.ReasonServiceImageArchitectureMismatch,
		inferencepolicy.ReasonServiceGPUCountOutsideScope:
		if v.ComponentKind == common.ComponentKindService {
			return "lvx service edit " + v.ComponentID + " --" + flags.ServiceInstanceType + " " + ec2offer.DefaultGPU.Type
		}
	}
	return v.CleanupCommand()
}

// InferencePolicyError blocks provider mutation when pending work depends on
// an unsupported inference configuration.
type InferencePolicyError struct {
	Violations []InferencePolicyViolation
}

func (e *InferencePolicyError) Error() string {
	if e == nil || len(e.Violations) == 0 {
		return ""
	}
	first := e.Violations[0]
	if len(e.Violations) == 1 {
		return fmt.Sprintf("%s has inference configuration outside the v0.1 scope", first.ComponentLabel())
	}
	return fmt.Sprintf("deployment contains %d inference operations outside the v0.1 scope", len(e.Violations))
}

// ValidateInferenceExecutionPlan rejects only unsupported pending inference
// work. Explicit deletes, project cascade deletes, and settled unsupported state are
// allowed because the planner excludes them from forward operations.
func ValidateInferenceExecutionPlan(project *types.Project, execPlan *planner.ExecutionPlan) error {
	// Reject hand-edited serving settings before any network or worker phase.
	// Delete-only and already settled images remain eligible for cleanup.
	if execPlan != nil && execPlan.Diff != nil {
		for _, image := range execPlan.Diff.Images.ToBuild {
			if err := validation.ImageInference(image); err != nil {
				return fmt.Errorf("image %s has invalid or inconsistent inference settings (%w). Use lvx image edit before deploy", image.ID, err)
			}
		}
		if project != nil {
			images := make(map[string]plan.Image, len(project.Assets.Images))
			for _, image := range project.Assets.Images {
				images[image.ID] = image
			}
			services := append(append([]types.Service(nil), execPlan.Diff.Services.ToCreate...), execPlan.Diff.Services.ToUpdate...)
			for _, service := range services {
				image, ok := images[service.Plan.ImageID]
				if !ok || image.Resolved == nil {
					continue
				}
				if err := validation.ImageInference(image); err != nil {
					return fmt.Errorf("service %s uses an image with inconsistent inference settings", service.ID)
				}
			}
		}
	}
	violations := PendingInferencePolicyViolations(project, execPlan)
	if len(violations) == 0 {
		return nil
	}
	return &InferencePolicyError{Violations: violations}
}

// PendingInferencePolicyViolations classifies pending image builds and service
// rollouts against the central inference policy.
func PendingInferencePolicyViolations(project *types.Project, execPlan *planner.ExecutionPlan) []InferencePolicyViolation {
	if execPlan == nil || execPlan.Diff == nil {
		return nil
	}
	var violations []InferencePolicyViolation
	blockedImages := make(map[string]InferencePolicyViolation)
	for _, image := range execPlan.Diff.Images.ToBuild {
		if violation, ok := classifyPendingImage(image); ok {
			violations = append(violations, violation)
			blockedImages[image.ID] = violation
		}
	}
	if project == nil {
		return violations
	}
	images := make(map[string]plan.Image, len(project.Assets.Images))
	for _, image := range project.Assets.Images {
		images[image.ID] = image
	}
	for _, service := range execPlan.Diff.Services.ToCreate {
		if violation, ok := classifyPendingService(service, images, pendingServiceCreateAction(service)); ok {
			if blockedImage, blocked := blockedImages[strings.TrimSpace(service.Plan.ImageID)]; blocked && !retainIndependentServicePolicyReasons(&violation, blockedImage) {
				continue
			}
			violations = append(violations, violation)
		}
	}
	for _, service := range execPlan.Diff.Services.ToUpdate {
		if violation, ok := classifyPendingService(service, images, inferencepolicy.ActionUpdate); ok {
			if blockedImage, blocked := blockedImages[strings.TrimSpace(service.Plan.ImageID)]; blocked && !retainIndependentServicePolicyReasons(&violation, blockedImage) {
				continue
			}
			violations = append(violations, violation)
		}
	}
	return violations
}

// retainIndependentServicePolicyReasons removes reasons already reported
// against a blocked image while preserving service failures the user can fix
// independently. Image architecture mismatches are derivative when the image's
// own architecture is invalid and therefore are not presented as a second fix.
func retainIndependentServicePolicyReasons(violation *InferencePolicyViolation, blockedImage InferencePolicyViolation) bool {
	if violation == nil {
		return false
	}
	imageArchitectureBlocked := slices.Contains(blockedImage.Result.Reasons, inferencepolicy.ReasonImageArchitectureOutsideScope)
	reasons := violation.Result.Reasons[:0]
	for _, reason := range violation.Result.Reasons {
		if isServicePolicyReason(reason) && !(imageArchitectureBlocked && isServiceImageArchitectureReason(reason)) {
			reasons = append(reasons, reason)
		}
	}
	violation.Result.Reasons = reasons
	return len(reasons) > 0
}

func isServiceImageArchitectureReason(reason inferencepolicy.Reason) bool {
	return reason == inferencepolicy.ReasonServiceImageArchitectureUnknown ||
		reason == inferencepolicy.ReasonServiceImageArchitectureMismatch
}

func isServicePolicyReason(reason inferencepolicy.Reason) bool {
	switch reason {
	case inferencepolicy.ReasonServiceAcceleratorOutsideScope,
		inferencepolicy.ReasonServiceArchitectureOutsideScope,
		inferencepolicy.ReasonServiceImageArchitectureUnknown,
		inferencepolicy.ReasonServiceImageArchitectureMismatch,
		inferencepolicy.ReasonServiceGPUCountOutsideScope,
		inferencepolicy.ReasonServiceTensorParallelOutsideScope:
		return true
	default:
		return false
	}
}

func classifyPendingImage(image plan.Image) (InferencePolicyViolation, bool) {
	if image.Resolved == nil {
		return InferencePolicyViolation{}, false
	}
	input := inferenceInputForImage(image, pendingImageAction(image))
	return classifyPendingInference(common.ComponentKindImage, image.ID, image.Name, input)
}

func classifyPendingService(service types.Service, images map[string]plan.Image, action inferencepolicy.Action) (InferencePolicyViolation, bool) {
	image, ok := images[strings.TrimSpace(service.Plan.ImageID)]
	if !ok || image.Resolved == nil {
		return InferencePolicyViolation{}, false
	}
	input := inferenceInputForImage(image, action)
	input.Service = &inferencepolicy.Service{
		Accelerator:        coherentServiceAccelerator(service.Plan),
		Architecture:       strings.TrimSpace(service.Plan.Architecture),
		ImageArchitecture:  strings.TrimSpace(image.Resolved.Architecture),
		FleetGPUCount:      gpuSnapshotCount(service.Plan.InstanceType, service.Plan.GPU),
		TensorParallelSize: plan.EffectiveTensorParallelSize(service.Plan.TensorParallelSize),
	}
	return classifyPendingInference(common.ComponentKindService, service.ID, service.Plan.Name, input)
}

func inferenceInputForImage(image plan.Image, action inferencepolicy.Action) inferencepolicy.Input {
	resolved := image.Resolved
	tag := ""
	if resolved != nil && resolved.Model.Source.HuggingFace != nil {
		tag = strings.TrimSpace(resolved.Model.Source.HuggingFace.PipelineTag)
	}
	input := inferencepolicy.Input{
		Runtime: inferencepolicy.Runtime{Explicit: true},
		Model: inferencepolicy.Model{
			PipelineMetadataAvailable: tag != "",
			PipelineTag:               tag,
		},
		Action: action,
	}
	if resolved != nil {
		input.Model.TextOnlyCompatible = resolved.TextOnly && inferencepolicy.TextOnlyIntegration(resolved.Model.Source, string(resolved.Runtime.Type), resolved.Runtime.Tag)
		input.Model.MultimodalKnown = inferencepolicy.KnownMultimodal(resolved.Model.Source)
		input.Runtime.ID = strings.TrimSpace(string(resolved.Runtime.Type))
		input.Runtime.Version = strings.TrimSpace(resolved.Runtime.Tag)
		input.Runtime.VersionExplicit = input.Runtime.Version != ""
		if defaultVersion, ok := catalog.RuntimeDefaultTag(input.Runtime.ID); ok {
			input.Runtime.DefaultVersion = defaultVersion
		}
		input.Image = &inferencepolicy.Image{
			Accelerator:         strings.TrimSpace(resolved.Accelerator),
			Architecture:        strings.TrimSpace(resolved.Architecture),
			BuildWorkerGPUCount: gpuSnapshotCount(image.InstanceType, resolved.GPU),
		}
	}
	return input
}

func classifyPendingInference(kind common.ComponentKind, id, name string, input inferencepolicy.Input) (InferencePolicyViolation, bool) {
	result := inferencepolicy.Classify(input)
	if !result.UnsupportedPendingWork {
		return InferencePolicyViolation{}, false
	}
	result.Reasons = blockingPolicyReasons(result.Reasons)
	return InferencePolicyViolation{
		ComponentKind: kind,
		ComponentID:   id,
		ComponentName: name,
		Input:         input,
		Result:        result,
	}, true
}

func blockingPolicyReasons(reasons []inferencepolicy.Reason) []inferencepolicy.Reason {
	blocking := reasons[:0]
	for _, reason := range reasons {
		switch reason {
		case inferencepolicy.ReasonPipelineMetadataUnverified,
			inferencepolicy.ReasonRuntimeVersionUnverified:
			continue
		default:
			blocking = append(blocking, reason)
		}
	}
	return blocking
}

func gpuSnapshotCount(instanceType string, gpu *plan.ImageGPU) int {
	if gpu == nil || !strings.EqualFold(strings.TrimSpace(gpu.InstanceType), strings.TrimSpace(instanceType)) {
		return 0
	}
	return gpu.Count
}

func coherentServiceAccelerator(service types.ServiceConfig) string {
	if gpuSnapshotCount(service.InstanceType, service.GPU) == 0 {
		return ""
	}
	return strings.TrimSpace(service.Accelerator)
}

func pendingImageAction(image plan.Image) inferencepolicy.Action {
	switch image.OnDeploy {
	case common.ActionCreate:
		return inferencepolicy.ActionCreate
	case common.ActionUpdate:
		return inferencepolicy.ActionUpdate
	default:
		return inferencepolicy.ActionRetry
	}
}

func pendingServiceCreateAction(service types.Service) inferencepolicy.Action {
	if service.OnDeploy == common.ActionCreate {
		return inferencepolicy.ActionCreate
	}
	return inferencepolicy.ActionRetry
}
