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

package servicescaling

import (
	"lvx-deploy/internal/types/common"
	plantypes "lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

// UpdateChangeKind classifies an ACTIVE service scaling UPDATE for user messaging.
type UpdateChangeKind int

const (
	UpdateChangeNone UpdateChangeKind = iota
	UpdateChangePolicyOnly
	UpdateChangeNoBootstrap
	UpdateChangeDownToZero
	UpdateChangeUpFromZero
	UpdateChangeUpWithBootstrap
)

// ClassifyActiveUpdate reports the scaling change kind for a deployed ACTIVE service UPDATE.
func ClassifyActiveUpdate(status state.ServiceStatus, rec *state.ServiceReconciledScaling, scaling plantypes.ServiceScaling) UpdateChangeKind {
	if status != state.ServiceStatusActive {
		return UpdateChangeNone
	}
	asgPending, policyPending := ReconcilePending(rec, scaling, true)
	if !asgPending && !policyPending {
		return UpdateChangeNone
	}
	if !asgPending && policyPending {
		return UpdateChangePolicyOnly
	}
	if ScaleToZeroPlan(scaling) {
		return UpdateChangeDownToZero
	}
	if UpdateNeedsBootstrapWait(rec, scaling, asgPending, policyPending) {
		if ReconciledScaleToZero(rec) {
			return UpdateChangeUpFromZero
		}
		return UpdateChangeUpWithBootstrap
	}
	if policyPending {
		return UpdateChangeNoBootstrap
	}
	return UpdateChangeNoBootstrap
}

// ReconciledScaleToZero reports whether the last applied capacity was explicitly zero.
func ReconciledScaleToZero(rec *state.ServiceReconciledScaling) bool {
	if rec == nil {
		return false
	}
	return rec.MinInstances == 0 && rec.MaxInstances == 0
}

// ActiveUpdateRequiresNetworkEdge reports whether an ACTIVE service UPDATE needs edge (ALB/TG path).
func ActiveUpdateRequiresNetworkEdge(status state.ServiceStatus, rec *state.ServiceReconciledScaling, scaling plantypes.ServiceScaling) bool {
	switch ClassifyActiveUpdate(status, rec, scaling) {
	case UpdateChangeDownToZero, UpdateChangePolicyOnly, UpdateChangeNoBootstrap:
		return false
	default:
		return true
	}
}

// DeployNeedsNetworkEdge reports whether a planned service deploy operation requires network edge.
func DeployNeedsNetworkEdge(onDeploy common.Action, status state.ServiceStatus, rec *state.ServiceReconciledScaling, scaling plantypes.ServiceScaling) bool {
	if onDeploy == common.ActionCreate {
		return true
	}
	if onDeploy != common.ActionUpdate {
		return false
	}
	if status != state.ServiceStatusActive {
		return true
	}
	return ActiveUpdateRequiresNetworkEdge(status, rec, scaling)
}

// PlanInfoLine returns an (ℹ) plan step line for kind, or empty when none applies.
func PlanInfoLine(kind UpdateChangeKind) string {
	switch kind {
	case UpdateChangePolicyOnly:
		return "Autoscaling policy change only. No need to wait for instances to start"
	case UpdateChangeNoBootstrap:
		return "Capacity change only. No need to wait for instances to start"
	case UpdateChangeUpFromZero:
		return "New instance(s) launch; inference health wait often takes 10–20+ min on GPU (no image rebuild)"
	case UpdateChangeUpWithBootstrap:
		return "New or additional capacity may launch; instance and inference health wait often takes 10–20+ min on GPU"
	default:
		return ""
	}
}

// DeployEditHintLine returns post-edit deploy hints (not shown on lvx plan substeps).
func DeployEditHintLine(kind UpdateChangeKind) string {
	switch kind {
	case UpdateChangeDownToZero:
		return "Next deploy will terminate running instances; endpoints may be unhealthy until you scale back up and deploy again"
	default:
		return PlanInfoLine(kind)
	}
}

// ProvisionStreamLine returns the post-provision stream status when bootstrap still runs on UPDATE.
func ProvisionStreamLine(serviceName string, kind UpdateChangeKind) string {
	switch kind {
	case UpdateChangeUpFromZero:
		return "Service " + serviceName + " scaling up - new instance(s) and inference readiness (often 10–20 min on GPU; no rebuild)"
	case UpdateChangeUpWithBootstrap:
		return "Service " + serviceName + " scaled - verifying capacity and inference readiness (often 10–20 min on GPU when new instances launch)"
	default:
		return "Service " + serviceName + " scaled - verifying capacity and inference readiness"
	}
}
