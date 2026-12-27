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

	"lvx-deploy/internal/types/common"
	plantypes "lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

func TestClassifyActiveUpdate_UpFromZero(t *testing.T) {
	rec := &state.ServiceReconciledScaling{MinInstances: 0, MaxInstances: 0}
	scaling := plantypes.ServiceScaling{MinInstances: 1, MaxInstances: 1}
	if got := ClassifyActiveUpdate(state.ServiceStatusActive, rec, scaling); got != UpdateChangeUpFromZero {
		t.Fatalf("kind = %v, want UpFromZero", got)
	}
}

func TestClassifyActiveUpdate_DownToZero(t *testing.T) {
	rec := &state.ServiceReconciledScaling{MinInstances: 1, MaxInstances: 1}
	scaling := plantypes.ServiceScaling{MinInstances: 0, MaxInstances: 0}
	if got := ClassifyActiveUpdate(state.ServiceStatusActive, rec, scaling); got != UpdateChangeDownToZero {
		t.Fatalf("kind = %v, want DownToZero", got)
	}
}

func TestClassifyActiveUpdate_NoBootstrap(t *testing.T) {
	rec := &state.ServiceReconciledScaling{MinInstances: 1, MaxInstances: 5, ConcurrencyTarget: 1.8}
	scaling := plantypes.ServiceScaling{MinInstances: 1, MaxInstances: 10}
	if got := ClassifyActiveUpdate(state.ServiceStatusActive, rec, scaling); got != UpdateChangeNoBootstrap {
		t.Fatalf("kind = %v, want NoBootstrap", got)
	}
}

func TestClassifyActiveUpdate_FixedSizeUp(t *testing.T) {
	rec := &state.ServiceReconciledScaling{MinInstances: 1, MaxInstances: 1}
	scaling := plantypes.ServiceScaling{MinInstances: 2, MaxInstances: 2}
	if got := ClassifyActiveUpdate(state.ServiceStatusActive, rec, scaling); got != UpdateChangeUpWithBootstrap {
		t.Fatalf("kind = %v, want UpWithBootstrap", got)
	}
}

func TestPlanInfoLine_NonEmptyForPlanKinds(t *testing.T) {
	for _, kind := range []UpdateChangeKind{
		UpdateChangeUpFromZero,
		UpdateChangeUpWithBootstrap,
		UpdateChangeNoBootstrap,
		UpdateChangePolicyOnly,
	} {
		if PlanInfoLine(kind) == "" {
			t.Fatalf("empty plan line for kind %v", kind)
		}
	}
	if PlanInfoLine(UpdateChangeDownToZero) != "" {
		t.Fatal("scale-to-zero hint belongs on service edit, not lvx plan substeps")
	}
}

func TestDeployEditHintLine_DownToZero(t *testing.T) {
	if got := DeployEditHintLine(UpdateChangeDownToZero); got == "" {
		t.Fatal("expected edit hint for scale to zero")
	}
}

func TestDeployNeedsNetworkEdge_ScaleToZeroUpdate(t *testing.T) {
	rec := &state.ServiceReconciledScaling{MinInstances: 1, MaxInstances: 1}
	scaling := plantypes.ServiceScaling{MinInstances: 0, MaxInstances: 0}
	if DeployNeedsNetworkEdge(common.ActionUpdate, state.ServiceStatusActive, rec, scaling) {
		t.Fatal("scale-to-zero UPDATE should not require network edge")
	}
	if !DeployNeedsNetworkEdge(common.ActionCreate, "", nil, scaling) {
		t.Fatal("service CREATE should require network edge")
	}
}
