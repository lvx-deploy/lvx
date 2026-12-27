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
	"testing"

	plantypes "lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

func TestUpdateSkipsBootstrapWait_ElasticMaxOnly(t *testing.T) {
	rec := &state.ServiceReconciledScaling{MinInstances: 1, MaxInstances: 5, ConcurrencyTarget: 1.8}
	scaling := plantypes.ServiceScaling{MinInstances: 1, MaxInstances: 10}
	if !UpdateSkipsBootstrapWait(rec, scaling, true) {
		t.Fatal("expected max-only elastic update to skip bootstrap wait")
	}
}

func TestUpdateNeedsBootstrapWait_PolicyOnly(t *testing.T) {
	rec := &state.ServiceReconciledScaling{MinInstances: 1, MaxInstances: 5, ConcurrencyTarget: 1.8}
	scaling := plantypes.ServiceScaling{MinInstances: 1, MaxInstances: 5, ConcurrencyTarget: 2.0}
	if UpdateNeedsBootstrapWait(rec, scaling, false, true) {
		t.Fatal("policy-only update should not need bootstrap wait")
	}
}

func TestUpdateNeedsBootstrapWait_FixedSize(t *testing.T) {
	rec := &state.ServiceReconciledScaling{MinInstances: 1, MaxInstances: 1}
	scaling := plantypes.ServiceScaling{MinInstances: 2, MaxInstances: 2}
	if !UpdateNeedsBootstrapWait(rec, scaling, true, false) {
		t.Fatal("fixed-size capacity change should need bootstrap wait")
	}
}

func TestNorm_ScaleToZeroPlan(t *testing.T) {
	n := Norm(plantypes.ServiceScaling{MinInstances: 0, MaxInstances: 0})
	if n.Min != 0 || n.Max != 0 || !n.SetDesiredCap {
		t.Fatalf("norm = %+v, want fixed 0/0", n)
	}
}

func TestDeployNorm_FirstCreateDefaults(t *testing.T) {
	n := DeployNorm(plantypes.ServiceScaling{MinInstances: 0, MaxInstances: 0}, nil)
	if n.Min != 1 || n.Max != 1 {
		t.Fatalf("norm = %+v, want 1/1 default before first reconcile", n)
	}
}

func TestBootstrapRequirement(t *testing.T) {
	required, exact := BootstrapRequirement(plantypes.ServiceScaling{MinInstances: 2, MaxInstances: 2}, nil)
	if required != 2 || !exact {
		t.Fatalf("fixed requirement = (%d, %t), want (2, true)", required, exact)
	}

	required, exact = BootstrapRequirement(plantypes.ServiceScaling{MinInstances: 2, MaxInstances: 5}, nil)
	if required != 2 || exact {
		t.Fatalf("elastic requirement = (%d, %t), want (2, false)", required, exact)
	}
}

func TestBootstrapPopulationReady(t *testing.T) {
	if BootstrapPopulationReady(1, 1, 2, true) {
		t.Fatal("one ready instance must not satisfy a two-instance bootstrap target")
	}
	if !BootstrapPopulationReady(2, 2, 2, true) {
		t.Fatal("two ready instances should satisfy a two-instance bootstrap target")
	}
	if BootstrapPopulationReady(1, 2, 1, true) {
		t.Fatal("a healthy predecessor overlap must not satisfy an exact scale-in target")
	}
	if !BootstrapPopulationReady(1, 2, 1, false) {
		t.Fatal("elastic capacity above its minimum should satisfy bootstrap")
	}
	if BootstrapPopulationReady(0, 0, 0, true) {
		t.Fatal("zero capacity must be handled by skipping bootstrap, not a successful wait")
	}
}

func TestDeployNorm_ExplicitScaleToZero(t *testing.T) {
	prior := &state.ServiceReconciledScaling{MinInstances: 1, MaxInstances: 1}
	n := DeployNorm(plantypes.ServiceScaling{MinInstances: 0, MaxInstances: 0}, prior)
	if n.Min != 0 || n.Max != 0 {
		t.Fatalf("norm = %+v, want 0/0", n)
	}
}

func TestBlocksNetworkEdgeDelete(t *testing.T) {
	zero := plantypes.ServiceScaling{MinInstances: 0, MaxInstances: 0}
	rec := &state.ServiceReconciledScaling{MinInstances: 1, MaxInstances: 1}
	if BlocksNetworkEdgeDelete(zero, rec) {
		t.Fatal("pending scale-to-zero should not block edge delete in plan")
	}
	if !BlocksNetworkEdgeDelete(zero, nil) {
		t.Fatal("omitted scaling (0/0, no reconcile) should block edge delete")
	}
	if !BlocksNetworkEdgeDelete(plantypes.ServiceScaling{MinInstances: 1, MaxInstances: 1}, rec) {
		t.Fatal("non-zero plan should block edge delete")
	}
}

func TestHoldsInstanceCapacity(t *testing.T) {
	zero := plantypes.ServiceScaling{MinInstances: 0, MaxInstances: 0}
	rec := &state.ServiceReconciledScaling{MinInstances: 0, MaxInstances: 0}
	if HoldsInstanceCapacity(zero, rec) {
		t.Fatal("reconciled 0/0 should not hold capacity")
	}
	recPending := &state.ServiceReconciledScaling{MinInstances: 1, MaxInstances: 1}
	if !HoldsInstanceCapacity(zero, recPending) {
		t.Fatal("unreconciled scale-to-zero plan should hold capacity until deploy")
	}
	if !HoldsInstanceCapacity(plantypes.ServiceScaling{MinInstances: 1, MaxInstances: 1}, rec) {
		t.Fatal("non-zero plan should hold capacity")
	}
}

func TestUpdateNeedsBootstrapWait_ScaleToZero(t *testing.T) {
	rec := &state.ServiceReconciledScaling{MinInstances: 1, MaxInstances: 1}
	scaling := plantypes.ServiceScaling{MinInstances: 0, MaxInstances: 0}
	if UpdateNeedsBootstrapWait(rec, scaling, true, false) {
		t.Fatal("scale-to-zero should not need bootstrap wait")
	}
}

func TestReconcilePending_WithReconciled(t *testing.T) {
	rec := &state.ServiceReconciledScaling{MinInstances: 1, MaxInstances: 5, ConcurrencyTarget: 1.8}
	scaling := plantypes.ServiceScaling{MinInstances: 1, MaxInstances: 10, ConcurrencyTarget: 1.8}
	asg, policy := ReconcilePending(rec, scaling, false)
	if !asg || policy {
		t.Fatalf("asg=%v policy=%v", asg, policy)
	}
}

func TestConcurrencyPolicyChangeIsReconciledWithoutCapacityChange(t *testing.T) {
	rec := &state.ServiceReconciledScaling{MinInstances: 1, MaxInstances: 3, ConcurrencyTarget: 1.8}
	scaling := plantypes.ServiceScaling{MinInstances: 1, MaxInstances: 3, ConcurrencyTarget: 2.5}
	asg, policy := ReconcilePending(rec, scaling, true)
	if asg || !policy {
		t.Fatalf("asg=%v policy=%v", asg, policy)
	}
	snapshot := ReconciledSnapshot(scaling, rec)
	if snapshot.ConcurrencyTarget != 2.5 || !snapshot.Matches(scaling, Norm(scaling)) {
		t.Fatalf("snapshot: %+v", snapshot)
	}
}

func TestDefaultTargetReconcilesWithoutPerpetualDrift(t *testing.T) {
	scaling := plantypes.ServiceScaling{MinInstances: 1, MaxInstances: 3}
	rec := ReconciledSnapshot(scaling, nil)
	if rec.ConcurrencyTarget != 1 || !rec.Matches(scaling, Norm(scaling)) {
		t.Fatalf("snapshot = %+v", rec)
	}
	if asg, policy := ReconcilePending(&rec, scaling, true); asg || policy {
		t.Fatalf("default target drift: asg=%v policy=%v", asg, policy)
	}
}
