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

package image

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"lvx-deploy/internal/clioutput"
	"lvx-deploy/internal/inferencepolicy"
	"lvx-deploy/internal/instance"
	"lvx-deploy/internal/types/plan"
)

func TestValidateImageInstancePolicy_QualifiedSingleGPUShapes(t *testing.T) {
	for _, model := range []string{"A10G", "T4", "L4"} {
		t.Run(model, func(t *testing.T) {
			choice := instance.Choice{
				Type:         "qualified.xlarge",
				Architecture: inferencepolicy.ArchitectureX8664,
				Accelerator:  inferencepolicy.AcceleratorNVIDIA,
				GPU:          &plan.ImageGPU{InstanceType: "qualified.xlarge", Model: model, Count: 1, MemoryMiB: 16384},
			}
			if err := validateImageInstancePolicy(context.Background(), choice, inferencepolicy.ActionCreate, "Image test", ""); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestValidateImageInstancePolicy_RejectsOutsideShapeClass(t *testing.T) {
	tests := []struct {
		name   string
		choice instance.Choice
		want   string
	}{
		{name: "CPU", choice: instance.Choice{Type: "c7i.large", Architecture: "x86_64"}, want: "accelerator unknown"},
		{name: "AMD", choice: instance.Choice{Type: "g4ad.xlarge", Architecture: "x86_64", Accelerator: "amd", GPU: &plan.ImageGPU{InstanceType: "g4ad.xlarge", Count: 1}}, want: "accelerator amd"},
		{name: "ARM", choice: instance.Choice{Type: "g5g.xlarge", Architecture: "arm64", Accelerator: "nvidia", GPU: &plan.ImageGPU{InstanceType: "g5g.xlarge", Count: 1}}, want: "architecture arm64"},
		{name: "multi GPU", choice: instance.Choice{Type: "g5.12xlarge", Architecture: "x86_64", Accelerator: "nvidia", GPU: &plan.ImageGPU{InstanceType: "g5.12xlarge", Count: 4}}, want: "4 image-build GPUs"},
		{name: "missing GPU snapshot", choice: instance.Choice{Type: "g5.xlarge", Architecture: "x86_64", Accelerator: "nvidia"}, want: "0 image-build GPUs"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var out bytes.Buffer
			ctx := clioutput.WithPresenter(context.Background(), clioutput.NewTestConsolePresenter(&out, &out))
			err := validateImageInstancePolicy(ctx, tt.choice, inferencepolicy.ActionCreate, "Image test (img-test)", "lvx image edit img-test --instance-type g5.xlarge")
			if err == nil {
				t.Fatal("expected rejection")
			}
			for _, want := range []string{tt.want, "x86_64 instance with exactly one NVIDIA GPU", "lvx image edit img-test --instance-type g5.xlarge"} {
				if !strings.Contains(out.String(), want) {
					t.Fatalf("output missing %q:\n%s", want, out.String())
				}
			}
		})
	}
}
