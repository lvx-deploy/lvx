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
	"lvx-deploy/internal/defaults"
	plantypes "lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

// ScaleToZeroPlan reports whether plan scaling targets zero fixed capacity (min and max both 0).
func ScaleToZeroPlan(scaling plantypes.ServiceScaling) bool {
	return scaling.MinInstances == 0 && scaling.MaxInstances == 0
}

// Norm derives deploy-normalized capacity from plan scaling (plan is authoritative for display and diffs).
func Norm(scaling plantypes.ServiceScaling) state.ServiceScalingNorm {
	if ScaleToZeroPlan(scaling) {
		return normFromInts(0, 0)
	}
	min := scaling.MinInstances
	max := scaling.MaxInstances
	if max <= 0 {
		if min > 0 {
			max = min
		} else {
			min, max = defaults.ServiceMinInstances, defaults.ServiceMaxInstances
		}
	}
	if max < min {
		max = min
	}
	return normFromInts(min, max)
}

// DeployNorm derives capacity for AWS reconcile. Omitted plan scaling (0/0) before the first
// reconcile defaults to 1/1; explicit 0/0 after reconcile scales the ASG to zero.
func DeployNorm(scaling plantypes.ServiceScaling, prior *state.ServiceReconciledScaling) state.ServiceScalingNorm {
	if ScaleToZeroPlan(scaling) && prior == nil {
		return normFromInts(defaults.ServiceMinInstances, defaults.ServiceMaxInstances)
	}
	return Norm(scaling)
}

// BootstrapRequirement returns the capacity deploy must observe as healthy and
// whether the active population must match it exactly. Fixed-size services own
// desired capacity, so predecessor/replacement overlap must settle. Target
// tracking owns elastic desired capacity, so deploy guarantees only the minimum.
func BootstrapRequirement(scaling plantypes.ServiceScaling, prior *state.ServiceReconciledScaling) (required int32, exact bool) {
	n := DeployNorm(scaling, prior)
	return n.Min, n.SetDesiredCap
}

// BootstrapPopulationReady reports whether the observed healthy/InService
// population satisfies the deploy-owned bootstrap requirement.
func BootstrapPopulationReady(observed, total int, required int32, exact bool) bool {
	if required <= 0 || int32(observed) < required {
		return false
	}
	return !exact || total == int(required)
}

// HoldsInstanceCapacity reports whether an ACTIVE service still runs or has not yet reconciled
// plan scale-to-zero (blocks shared network edge teardown).
func HoldsInstanceCapacity(planScaling plantypes.ServiceScaling, reconciled *state.ServiceReconciledScaling) bool {
	if !ScaleToZeroPlan(planScaling) {
		return true
	}
	if reconciled == nil {
		return true
	}
	return reconciled.MinInstances > 0 || reconciled.MaxInstances > 0
}

// BlocksNetworkEdgeDelete reports whether planning network edge removal should be rejected
// for an ACTIVE service. Explicit scale-to-zero (reconciled snapshot present) is allowed:
// deploy scales the service down before edge delete runs.
func BlocksNetworkEdgeDelete(planScaling plantypes.ServiceScaling, reconciled *state.ServiceReconciledScaling) bool {
	if ScaleToZeroPlan(planScaling) {
		return reconciled == nil
	}
	return HoldsInstanceCapacity(planScaling, reconciled)
}

func normFromInts(min, max int) state.ServiceScalingNorm {
	if max < min {
		max = min
	}
	elastic := max > min
	return state.ServiceScalingNorm{
		Min:           int32(min),
		Max:           int32(max),
		Elastic:       elastic,
		SetDesiredCap: !elastic,
	}
}

// ReconciledSnapshot returns the capacity snapshot to persist after a successful reconcile.
func ReconciledSnapshot(scaling plantypes.ServiceScaling, prior *state.ServiceReconciledScaling) state.ServiceReconciledScaling {
	n := DeployNorm(scaling, prior)
	return state.ServiceReconciledScaling{
		MinInstances:      int(n.Min),
		MaxInstances:      int(n.Max),
		ConcurrencyTarget: scaling.EffectiveConcurrencyTarget(),
	}
}

// ReconcilePending reports whether ASG capacity or the scaling policy need reconciliation.
// When rec is nil and assumeWhenMissing is true (planned UPDATE), capacity is treated as pending.
func ReconcilePending(rec *state.ServiceReconciledScaling, scaling plantypes.ServiceScaling, assumeWhenMissing bool) (asg, policy bool) {
	n := Norm(scaling)
	if rec == nil {
		if assumeWhenMissing {
			return true, n.Elastic
		}
		return false, false
	}
	asg = int32(rec.MinInstances) != n.Min || int32(rec.MaxInstances) != n.Max
	policy = rec.ConcurrencyTarget != scaling.EffectiveConcurrencyTarget()
	return asg, policy
}

// UpdateNeedsBootstrapWait reports whether instance/inference waits apply after a scaling UPDATE.
func UpdateNeedsBootstrapWait(rec *state.ServiceReconciledScaling, scaling plantypes.ServiceScaling, asgPending, policyPending bool) bool {
	if !asgPending && !policyPending {
		return false
	}
	if !asgPending {
		return false
	}
	n := Norm(scaling)
	if n.Max == 0 {
		return false
	}
	if n.SetDesiredCap || !n.Elastic {
		return true
	}
	return !UpdateSkipsBootstrapWait(rec, scaling, asgPending)
}

// UpdateSkipsBootstrapWait mirrors provision-only bootstrap gating for ACTIVE service UPDATEs.
func UpdateSkipsBootstrapWait(rec *state.ServiceReconciledScaling, scaling plantypes.ServiceScaling, asgPending bool) bool {
	if !asgPending {
		return true
	}
	n := Norm(scaling)
	if n.SetDesiredCap {
		return false
	}
	if !n.Elastic {
		return false
	}
	if rec == nil {
		return false
	}
	return n.Min <= int32(rec.MinInstances)
}
