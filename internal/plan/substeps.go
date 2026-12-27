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

package plan

import (
	"fmt"
	"strings"

	"lvx-deploy/internal/planner"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

// OperationSubstep pairs a canonical step key with its human-readable label.
type OperationSubstep struct {
	Key     string
	Display string
}

// SubstepsOptions configures SubstepsForOperation.
type SubstepsOptions struct {
	Diff    *planner.DiffResult
	Verbose bool
}

// SubstepsForOperation returns journal-aligned substeps that would run for an operation.
// When opts.Diff is set, network and service UPDATE steps are filtered to match deploy audit
// and reconciled scaling (same list verbose plan and dry-run use).
func SubstepsForOperation(op planner.Operation, opts SubstepsOptions) []OperationSubstep {
	substeps := journalSubstepsForOperation(op, opts)
	if op.ComponentType == common.ComponentKindNetwork {
		substeps = filterPendingNetworkSubsteps(op, opts.Diff, substeps)
	}
	if op.ComponentType == common.ComponentKindService {
		substeps = filterPendingServiceSubsteps(op, opts.Diff, substeps)
	}
	if op.ComponentType == common.ComponentKindEndpoint {
		substeps = filterPendingEndpointSubsteps(op, opts.Diff, substeps)
	}
	return substeps
}

func journalSubstepsForOperation(op planner.Operation, opts SubstepsOptions) []OperationSubstep {
	switch op.ComponentType {
	case common.ComponentKindNetwork:
		return substepsForNetworkOperation(op)
	case common.ComponentKindService:
		return substepsForServiceOperation(op)
	case common.ComponentKindEndpoint:
		return substepsForEndpointOperation(op, opts)
	case common.ComponentKindKey:
		return substepsForKeyOperation(op, opts)
	case common.ComponentKindProjectStorage:
		return []OperationSubstep{{Display: "Create S3 staging bucket"}}
	case common.ComponentKindAuthBinaries:
		return substepsForAuthBinaries(opts)
	case common.ComponentKindAuthManifest:
		return []OperationSubstep{{Display: "Write pending service auth manifests to S3"}}
	case common.ComponentKindCredentials:
		return substepsForCredentialsOperation(op)
	case common.ComponentKindStagingWorker:
		return []OperationSubstep{{Display: "Launch model staging ephemeral worker"}}
	case common.ComponentKindModel:
		return substepsForModelOperation(op, opts)
	case common.ComponentKindImage:
		return substepsForImageOperation(op, opts)
	case common.ComponentKindProject:
		return substepsForProjectShellOperation(op)
	default:
		return nil
	}
}

func substepsForAuthBinaries(opts SubstepsOptions) []OperationSubstep {
	required := map[string]bool{}
	if opts.Diff != nil {
		for _, image := range opts.Diff.Images.ToBuild {
			if image.Resolved == nil {
				continue
			}
			switch strings.ToLower(strings.TrimSpace(image.Resolved.Architecture)) {
			case "x86_64", "amd64":
				required["amd64"] = true
			case "arm64", "aarch64":
				required["arm64"] = true
			}
		}
	}
	// Synthetic-operation callers without a diff use the v0.1-supported path.
	if len(required) == 0 {
		required["amd64"] = true
	}
	substeps := make([]OperationSubstep, 0, len(required))
	for _, architecture := range []string{"amd64", "arm64"} {
		if required[architecture] {
			substeps = append(substeps, OperationSubstep{Display: "Ensure lvx-auth-" + architecture + " is available in project storage"})
		}
	}
	return substeps
}

func substepsForKeyOperation(op planner.Operation, opts SubstepsOptions) []OperationSubstep {
	switch op.Action {
	case common.ActionCreate:
		return appendAuthSyncSubstepIfNeeded(visibleStepsFromOrder(
			types.AWSKeyDeployStepOrder, types.KeyStepMetadata, types.KeyStepDisplayName,
		), opts)
	case common.ActionUpdate:
		return appendAuthSyncSubstepIfNeeded([]OperationSubstep{{
			Key:     types.StepAWSKeyDeployComplete,
			Display: types.KeyStepDisplayName[types.StepAWSKeyDeployComplete],
		}}, opts)
	case common.ActionRotate:
		return appendAuthSyncSubstepIfNeeded(visibleStepsFromOrder(
			[]string{
				types.StepAWSKeyDeployStart,
				types.StepAWSKeyVerifyEndpoint,
				types.StepAWSKeySecretRotate,
				types.StepAWSKeyDeployComplete,
			},
			types.KeyStepMetadata,
			types.KeyStepDisplayName,
		), opts)
	case common.ActionDelete:
		return appendAuthSyncSubstepIfNeeded(visibleStepsFromOrder(
			types.AWSKeyDeleteStepOrder, types.KeyStepMetadata, types.KeyStepDisplayName,
		), opts)
	default:
		return nil
	}
}

func substepsForEndpointOperation(op planner.Operation, opts SubstepsOptions) []OperationSubstep {
	switch op.Action {
	case common.ActionCreate, common.ActionUpdate:
		ept, _ := op.Component.(types.Endpoint)
		stepOrder := types.AWSEndpointHTTPDeployStepOrder
		if strings.TrimSpace(ept.Plan.Hostname) != "" {
			stepOrder = types.AWSEndpointDeployStepOrder
		}
		return appendAuthSyncSubstepIfNeeded(visibleStepsFromOrder(
			stepOrder, types.EndpointStepMetadata, types.EndpointStepDisplayName,
		), opts)
	case common.ActionDelete:
		return appendAuthSyncSubstepIfNeeded(visibleStepsFromOrder(
			types.AWSEndpointDeleteStepOrder, types.EndpointStepMetadata, types.EndpointStepDisplayName,
		), opts)
	default:
		return nil
	}
}

func substepsForNetworkOperation(op planner.Operation) []OperationSubstep {
	_, ok := op.Component.(*types.Network)
	if !ok {
		return nil
	}

	var stepOrder []string
	switch op.Action {
	case common.ActionCreate, common.ActionUpdate, common.ActionRepair:
		switch op.ComponentID {
		case planner.NetworkFoundationComponentID, planner.NetworkFoundationRepairComponentID:
			stepOrder = types.AWSNetworkFoundationStepOrder
		case "network-edge":
			stepOrder = types.AWSNetworkEdgeStepOrder
		default:
			stepOrder = types.AWSDeployStepOrder
		}
	case common.ActionDelete:
		if op.ComponentID == "network-edge" {
			stepOrder = types.AWSNetworkEdgeDeleteStepOrder
		} else {
			stepOrder = types.AWSDeleteStepOrder
		}
	default:
		return nil
	}

	return visibleStepsFromOrder(stepOrder, types.StepMetadata, types.StepDisplayName)
}

func substepsForServiceOperation(op planner.Operation) []OperationSubstep {
	var stepOrder []string
	switch op.Action {
	case common.ActionCreate, common.ActionUpdate:
		stepOrder = types.AWSServiceDeployStepOrder
	case common.ActionDelete:
		stepOrder = types.AWSServiceDeleteStepOrder
	default:
		return nil
	}
	return visibleStepsFromOrder(stepOrder, types.ServiceStepMetadata, types.ServiceStepDisplayName)
}

func substepsForCredentialsOperation(op planner.Operation) []OperationSubstep {
	var steps []OperationSubstep
	switch op.ComponentID {
	case planner.DockerHubCredentialsComponentID:
		switch op.Action {
		case common.ActionCreate:
			steps = []OperationSubstep{
				{Display: "Store Docker Hub credentials in Secrets Manager"},
				{Display: "Create ECR pull-through cache rule"},
			}
		case common.ActionUpdate:
			steps = []OperationSubstep{
				{Display: "Update Docker Hub credentials in Secrets Manager"},
				{Display: "Update ECR pull-through cache rule"},
			}
		case common.ActionDelete:
			steps = []OperationSubstep{{Display: "Remove Docker Hub credentials secret"}}
		}
	case planner.HuggingFaceCredentialsComponentID:
		var stepLabel string
		switch op.Action {
		case common.ActionCreate:
			stepLabel = "Store Hugging Face token in Secrets Manager"
		case common.ActionUpdate:
			stepLabel = "Update Hugging Face token in Secrets Manager"
		case common.ActionDelete:
			stepLabel = "Remove Hugging Face credentials secret"
		}
		if stepLabel != "" {
			steps = []OperationSubstep{{Display: stepLabel}}
		}
	}
	return steps
}

func substepsForModelOperation(op planner.Operation, opts SubstepsOptions) []OperationSubstep {
	if op.Action == common.ActionDelete {
		return visibleDeleteSteps(types.AWSModelDeleteStepOrder, types.ModelStepMetadata, types.ModelStepDisplayName)
	}
	subject := operationComponentLabel(op.ComponentID, op.ComponentName)
	label := fmt.Sprintf("Add %s to model staging queue", subject)
	if model, ok := op.Component.(plan.Model); ok && opts.Diff != nil {
		for _, sm := range opts.Diff.State.Assets.StateModels {
			if sm.ID == model.ID && sm.Status == state.ModelStatusError {
				label = fmt.Sprintf("Retry staging %s (previous attempt failed)", subject)
				break
			}
		}
	}
	return []OperationSubstep{{Display: label}}
}

func substepsForImageOperation(op planner.Operation, opts SubstepsOptions) []OperationSubstep {
	if op.Action == common.ActionDelete {
		return visibleDeleteSteps(types.AWSImageDeleteStepOrder, types.ImageStepMetadata, types.ImageStepDisplayName)
	}
	img, ok := op.Component.(plan.Image)
	if !ok || img.Resolved == nil {
		return []OperationSubstep{{Display: "Build image (model acquisition + runtime pull in parallel, then bake)"}}
	}
	stateModels := []state.Model{}
	if opts.Diff != nil && opts.Diff.State != nil {
		stateModels = opts.Diff.State.Assets.StateModels
	}
	return imageBuildSubsteps(img, stateModels)
}

func substepsForProjectShellOperation(op planner.Operation) []OperationSubstep {
	if op.Action == common.ActionDelete {
		return visibleDeleteSteps(types.AWSProjectShellDeleteStepOrder, types.ProjectStepMetadata, types.ProjectStepDisplayName)
	}
	return nil
}

func visibleStepsFromOrder(stepOrder []string, metadata map[string]types.StepMeta, displayNames map[string]string) []OperationSubstep {
	var visible []OperationSubstep
	for _, key := range stepOrder {
		meta, hasMeta := metadata[key]
		if !hasMeta || !meta.Visible {
			continue
		}
		label, hasLabel := displayNames[key]
		if !hasLabel || label == "" {
			label = key
		}
		visible = append(visible, OperationSubstep{Key: key, Display: label})
	}
	return visible
}

func visibleDeleteSteps(stepOrder []string, metadata map[string]types.StepMeta, displayNames map[string]string) []OperationSubstep {
	return visibleStepsFromOrder(stepOrder, metadata, displayNames)
}
