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

	"lvx-deploy/internal/types/plan"

	"gopkg.in/yaml.v3"
)

func TestPlanTensorParallelSizeAlwaysPresent(t *testing.T) {
	raw, err := yaml.Marshal(plan.Service{
		Component:          plan.ComponentIDName("srv-1", "api"),
		ImageID:            "img-1",
		TensorParallelSize: plan.DefaultTensorParallelSize,
		Scaling:            plan.ServiceScaling{MinInstances: 1, MaxInstances: 1, ConcurrencyTarget: 1.8},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), "tensor_parallel_size: 1") {
		t.Fatalf("yaml = %s", raw)
	}

	raw, err = yaml.Marshal(plan.Service{
		Component:          plan.ComponentIDName("srv-2", "api"),
		ImageID:            "img-1",
		TensorParallelSize: 4,
		Scaling:            plan.ServiceScaling{MinInstances: 1, MaxInstances: 1, ConcurrencyTarget: 1.8},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), "tensor_parallel_size: 4") {
		t.Fatalf("yaml = %s", raw)
	}
}

func TestEffectiveTensorParallelSize(t *testing.T) {
	if plan.EffectiveTensorParallelSize(0) != 1 || plan.EffectiveTensorParallelSize(4) != 4 {
		t.Fatal("unexpected effective tensor parallel size")
	}
}
