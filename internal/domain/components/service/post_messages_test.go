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
	"strings"
	"testing"

	"lvx-deploy/internal/clioutput"
	"lvx-deploy/internal/command"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

func TestEditPostMessages_ScaleUpFromZero(t *testing.T) {
	h := &Handler{}
	min, max := 1, 1
	srv := types.Service{
		State: types.ServiceState{
			Status: state.ServiceStatusActive,
			ReconciledScaling: &state.ServiceReconciledScaling{
				MinInstances: 0,
				MaxInstances: 0,
			},
		},
		Plan: types.ServiceConfig{
			Scaling: plan.ServiceScaling{MinInstances: 1, MaxInstances: 1},
		},
	}
	msgs := h.EditPostMessages(nil, srv, &ServiceEditOptions{
		ScalingOptions: command.ScalingOptions{
			MinInstances: &min,
			MaxInstances: &max,
		},
	})
	if len(msgs) != 1 {
		t.Fatalf("msgs=%d, want 1", len(msgs))
	}
	if !strings.Contains(msgs[0].Details, "10–20+ min on GPU") {
		t.Fatalf("details=%q", msgs[0].Details)
	}
	if msgs[0].Level != clioutput.LevelHint {
		t.Fatalf("level=%v, want LevelHint", msgs[0].Level)
	}
}

func TestEditPostMessages_ScaleDownToZero(t *testing.T) {
	h := &Handler{}
	min, max := 0, 0
	srv := types.Service{
		State: types.ServiceState{
			Status: state.ServiceStatusActive,
			ReconciledScaling: &state.ServiceReconciledScaling{
				MinInstances: 1,
				MaxInstances: 1,
			},
		},
		Plan: types.ServiceConfig{
			Scaling: plan.ServiceScaling{MinInstances: 0, MaxInstances: 0},
		},
	}
	msgs := h.EditPostMessages(nil, srv, &ServiceEditOptions{
		ScalingOptions: command.ScalingOptions{
			MinInstances: &min,
			MaxInstances: &max,
		},
	})
	if len(msgs) != 1 {
		t.Fatalf("msgs=%d, want 1", len(msgs))
	}
	if !strings.Contains(msgs[0].Details, "terminate running instances") {
		t.Fatalf("details=%q", msgs[0].Details)
	}
	if msgs[0].Level != clioutput.LevelHint {
		t.Fatalf("level=%v, want LevelHint", msgs[0].Level)
	}
}

func TestEditPostMessages_MaxOnlyElasticWarns(t *testing.T) {
	h := &Handler{}
	max := 10
	srv := types.Service{
		State: types.ServiceState{
			Status: state.ServiceStatusActive,
			ReconciledScaling: &state.ServiceReconciledScaling{
				MinInstances: 1,
				MaxInstances: 5,
			},
		},
		Plan: types.ServiceConfig{
			Scaling: plan.ServiceScaling{MinInstances: 1, MaxInstances: 10},
		},
	}
	msgs := h.EditPostMessages(nil, srv, &ServiceEditOptions{
		ScalingOptions: command.ScalingOptions{MaxInstances: &max},
	})
	if len(msgs) != 1 || msgs[0].Level != clioutput.LevelWarning {
		t.Fatalf("msgs=%v, want autoscaling target tuning warning", msgs)
	}
}

func storageGiB(gib float64) int64 {
	const gibibyte = 1024 * 1024 * 1024
	return int64(gib * float64(gibibyte))
}
