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

	"lvx-deploy/internal/deploy/snapshot"
	"lvx-deploy/internal/planner"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/plan"
)

// operationTitle returns the natural-language text for an execution-plan operation,
// e.g. "Create network foundation" or "Stage model weights (mdl-123)".
//
// Synthetic operations are worded from their planner component ID, not ComponentName,
// because deploy and dry-run output still use ComponentName as a short subject.
func operationTitle(op planner.Operation, diff *planner.DiffResult) string {
	return operationSentence(op, diff, operationComponentLabel(op.ComponentID, op.ComponentName))
}

// planDiffHeading returns the Plan Diff block heading for op.
// Named components omit the name and id; both appear in the YAML hunk below.
func planDiffHeading(op planner.Operation, diff *planner.DiffResult) string {
	return operationSentence(op, diff, "")
}

// operationSentence words op as "<verb> <kind> <subject>"; subject is used only for
// named components (model, image, service, endpoint, key).
func operationSentence(op planner.Operation, diff *planner.DiffResult, subject string) string {
	verb := op.Action.Word()
	switch op.ComponentType {
	case common.ComponentKindNetwork:
		return networkOperationTitle(op, diff)
	case common.ComponentKindProjectStorage:
		return verb + " project storage bucket"
	case common.ComponentKindAuthBinaries:
		return "Upload lvx-auth sidecar binaries to project storage"
	case common.ComponentKindAuthManifest:
		return "Reconcile service auth manifests"
	case common.ComponentKindCredentials:
		return fmt.Sprintf("%s %s credential", verb, credentialsProviderName(op))
	case common.ComponentKindStagingWorker:
		return "Launch model staging ephemeral worker"
	case common.ComponentKindProject:
		return verb + " project bucket, workers, and IAM"
	case common.ComponentKindModel:
		if op.Action == common.ActionStaging {
			verb = "Stage"
		}
	case common.ComponentKindImage:
		if op.Action == common.ActionStaging {
			verb = "Build"
		}
	}
	title := strings.TrimSpace(fmt.Sprintf("%s %s %s", verb, op.ComponentType, subject))
	if op.Rewire {
		title += " routing"
	}
	return title
}

func networkOperationTitle(op planner.Operation, diff *planner.DiffResult) string {
	switch op.ComponentID {
	case planner.NetworkEdgeComponentID:
		return op.Action.Word() + " network edge"
	case planner.NetworkFoundationRepairComponentID:
		if diff != nil && snapshot.FoundationZoneExpansionRepair(op, diff) {
			return fmt.Sprintf("Expand network foundation to %d zones", foundationZoneCount(op))
		}
		return "Repair network foundation"
	default:
		return op.Action.Word() + " network foundation"
	}
}

func foundationZoneCount(op planner.Operation) int {
	net, ok := op.Component.(*types.Network)
	if !ok {
		return plan.DefaultNetworkZoneCount
	}
	if zones := net.Plan.FoundationZoneCount(); zones >= 1 {
		return zones
	}
	return plan.DefaultNetworkZoneCount
}

// modelStagingGroupOperationTitle words a grouped model-staging Order of Operations step.
func modelStagingGroupOperationTitle(diff *planner.DiffResult, launch bool, models []planner.Operation) string {
	n := len(models)
	if n == 0 {
		return "Launch model staging ephemeral worker"
	}
	if n == 1 {
		if launch {
			id := models[0].ComponentID
			if id == "" {
				id = models[0].ComponentName
			}
			return fmt.Sprintf("Add model to staging queue (%s)", id)
		}
		return operationTitle(models[0], diff)
	}
	if launch {
		return fmt.Sprintf("Stage %d models with one ephemeral worker", n)
	}
	return fmt.Sprintf("Stage %d models", n)
}

func credentialsProviderName(op planner.Operation) string {
	switch op.ComponentID {
	case planner.DockerHubCredentialsComponentID:
		return "Docker Hub"
	case planner.HuggingFaceCredentialsComponentID:
		return "Hugging Face"
	default:
		return strings.TrimSuffix(op.ComponentName, " credentials")
	}
}
