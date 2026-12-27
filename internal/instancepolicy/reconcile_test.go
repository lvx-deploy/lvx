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

package instancepolicy

import (
	"testing"

	"lvx-deploy/internal/ec2offer"
)

func TestClosestSameArchDefault(t *testing.T) {
	shapes := []Offering{
		{Shape: ec2offer.GPUShape{Type: "p5.48xlarge", Manufacturer: "NVIDIA", GPUCount: 8, GPUMemoryMiB: 81920, VCPU: 192}, Architecture: "x86_64"},
		{Shape: ec2offer.GPUShape{Type: "g4dn.xlarge", Manufacturer: "NVIDIA", GPUCount: 1, GPUMemoryMiB: 16384, VCPU: 4}, Architecture: "x86_64"},
	}
	choice, ok, far := closestSameArchDefault("x86_64", shapes)
	if !ok || far || choice.Shape.Type != "g4dn.xlarge" {
		t.Fatalf("got %#v ok=%v far=%v", choice, ok, far)
	}
}

func TestQualifiedAutomaticShapes_ExcludesKnownARMAndMultiGPU(t *testing.T) {
	shapes := []struct {
		typeName string
		count    int
		arch     string
	}{
		{typeName: "g5g.xlarge", count: 1, arch: "arm64"},
		{typeName: "p5.48xlarge", count: 8, arch: "x86_64"},
		{typeName: "g4dn.xlarge", count: 1, arch: "x86_64"},
	}
	var candidates []ec2offer.GPUShape
	for _, shape := range shapes {
		candidates = append(candidates, ec2offer.GPUShape{Type: shape.typeName, Manufacturer: "NVIDIA", GPUCount: shape.count, GPUMemoryMiB: 16384, Architecture: shape.arch})
	}
	got := qualifiedAutomaticShapes(candidates)
	if len(got) != 1 || got[0].Type != "g4dn.xlarge" {
		t.Fatalf("qualified shapes = %+v", got)
	}
}
