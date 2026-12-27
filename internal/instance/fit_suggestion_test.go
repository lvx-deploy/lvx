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

package instance

import (
	"strings"
	"testing"

	"lvx-deploy/internal/ec2offer"
	"lvx-deploy/internal/flags"
	"lvx-deploy/internal/instancepolicy"
)

func TestSuggestInstanceType(t *testing.T) {
	t.Parallel()

	g5xl := ec2offer.GPUShape{Type: "g5.xlarge", GPUCount: 1, GPUMemoryMiB: 22888, VCPU: 4}
	g512xl := ec2offer.GPUShape{Type: "g5.12xlarge", GPUCount: 4, GPUMemoryMiB: 22888, VCPU: 48}
	p4single := ec2offer.GPUShape{Type: "p4de.24xlarge", GPUCount: 1, GPUMemoryMiB: 98304, VCPU: 96}
	armShape := ec2offer.GPUShape{Type: "g5g.xlarge", GPUCount: 1, GPUMemoryMiB: 22888, VCPU: 4}

	offerings := instancepolicy.Snapshot{
		Checked: true,
		Shapes: []instancepolicy.Offering{
			{Shape: g5xl, Architecture: "x86_64"},
			{Shape: g512xl, Architecture: "x86_64"},
			{Shape: p4single, Architecture: "x86_64"},
			{Shape: armShape, Architecture: "arm64"},
		},
	}

	tests := []struct {
		name     string
		sizeGiB  float64
		gpuCount int
		memMiB   int
		arch     string
		want     string
	}{
		{
			name:     "fits on g5.xlarge no suggestion",
			sizeGiB:  14,
			gpuCount: 1,
			memMiB:   22888,
			arch:     "x86_64",
			want:     "",
		},
		{
			name:     "80gib suggests a single GPU type",
			sizeGiB:  80,
			gpuCount: 1,
			memMiB:   22888,
			arch:     "x86_64",
			want:     "Try --instance-type p4de.24xlarge.",
		},
		{
			name:     "oversize everything names largest",
			sizeGiB:  500,
			gpuCount: 1,
			memMiB:   22888,
			arch:     "x86_64",
			want:     "p4de.24xlarge",
		},
	}
	for _, tt := range tests {
		tt := tt
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got := FitSuggestion(FitInput{
				Size:              bytesForGiB(tt.sizeGiB),
				InstanceType:      "g5.xlarge",
				GPUCount:          tt.gpuCount,
				GPUMemoryMiB:      tt.memMiB,
				ImageArchitecture: tt.arch,
				Offerings:         offerings,
				InstanceTypeFlag:  flags.ImageInstanceType,
			})
			if tt.want == "" {
				if got != "" {
					t.Fatalf("got %q, want empty", got)
				}
				return
			}
			if !strings.Contains(got, tt.want) {
				t.Fatalf("got %q, want substring %q", got, tt.want)
			}
		})
	}

	t.Run("arm64 shape ignored for x86_64 image", func(t *testing.T) {
		t.Parallel()
		got := FitSuggestion(FitInput{
			Size:              bytesForGiB(80),
			InstanceType:      "g5g.xlarge",
			GPUCount:          1,
			GPUMemoryMiB:      22888,
			ImageArchitecture: "x86_64",
			Offerings:         offerings,
			InstanceTypeFlag:  flags.ImageInstanceType,
		})
		if !strings.Contains(got, "p4de.24xlarge") || strings.Contains(got, "g5g.xlarge") || strings.Contains(got, "g5.12xlarge") {
			t.Fatalf("got %q", got)
		}
	})

	t.Run("unchecked offerings", func(t *testing.T) {
		t.Parallel()
		got := FitSuggestion(FitInput{
			Size:              bytesForGiB(80),
			GPUCount:          1,
			GPUMemoryMiB:      22888,
			ImageArchitecture: "x86_64",
			Offerings:         instancepolicy.Snapshot{},
			InstanceTypeFlag:  flags.ImageInstanceType,
		})
		if got != "" {
			t.Fatalf("got %q", got)
		}
	})
}

func TestImageHardCapacityConfirmSection_IncludesSuggestion(t *testing.T) {
	img := imageWithStorage("g5.xlarge", bytesForGiB(80))
	img.Resolved.Architecture = "x86_64"
	offerings := instancepolicy.Snapshot{
		Checked: true,
		Shapes: []instancepolicy.Offering{
			{Shape: ec2offer.GPUShape{Type: "g5.xlarge", GPUCount: 1, GPUMemoryMiB: 22888}, Architecture: "x86_64"},
			{Shape: ec2offer.GPUShape{Type: "g5.12xlarge", GPUCount: 4, GPUMemoryMiB: 22888}, Architecture: "x86_64"},
			{Shape: ec2offer.GPUShape{Type: "p4de.24xlarge", GPUCount: 1, GPUMemoryMiB: 98304}, Architecture: "x86_64"},
		},
	}
	section, ok := ImageHardCapacityConfirmSection(img, offerings, flags.ImageInstanceType)
	if !ok || !strings.Contains(section, "p4de.24xlarge") || strings.Contains(section, "g5.12xlarge") {
		t.Fatalf("section = %q, ok=%v", section, ok)
	}
}

func bytesForGiB(gib float64) int64 {
	return int64(gib * float64(gibibyte))
}
