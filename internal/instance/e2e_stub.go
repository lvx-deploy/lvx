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
	"lvx-deploy/internal/defaults"
	"lvx-deploy/internal/ec2offer"
	"lvx-deploy/internal/instancepolicy"
)

func e2eStubRegionOfferings(region string) (instancepolicy.Offerings, bool) {
	if !defaults.E2EStubEC2OfferingsEnabled() {
		return instancepolicy.Offerings{}, false
	}
	types := map[string]struct{}{}
	for _, id := range []string{
		ec2offer.DefaultGPU.Type,
		"g5.12xlarge",
		"g6.xlarge",
		"g6.2xlarge",
		"g4dn.xlarge",
		"g5g.xlarge",
		"g4ad.xlarge",
		"p5.48xlarge",
		"c7i.large",
	} {
		types[id] = struct{}{}
	}
	shapes := []ec2offer.GPUShape{
		ec2offer.DefaultGPU,
		{Type: "g5.12xlarge", Manufacturer: "NVIDIA", GPUModel: "A10G", GPUCount: 4, GPUMemoryMiB: 22888, VCPU: 48},
		{Type: "g6.xlarge", Manufacturer: "NVIDIA", GPUModel: "L4", GPUCount: 1, GPUMemoryMiB: 22888, VCPU: 4},
		{Type: "g6.2xlarge", Manufacturer: "NVIDIA", GPUModel: "L4", GPUCount: 1, GPUMemoryMiB: 22888, VCPU: 8},
		{Type: "g4dn.xlarge", Manufacturer: "NVIDIA", GPUModel: "T4", GPUCount: 1, GPUMemoryMiB: 16384, VCPU: 4},
		{Type: "g5g.xlarge", Manufacturer: "NVIDIA", GPUModel: "T4G", GPUCount: 1, GPUMemoryMiB: 16384, VCPU: 4, Architecture: "arm64"},
		{Type: "p5.48xlarge", Manufacturer: "NVIDIA", GPUModel: "H100", GPUCount: 8, GPUMemoryMiB: 81920, VCPU: 192},
	}
	return instancepolicy.Offerings{
		Region:     region,
		Types:      types,
		Shapes:     shapes,
		HaveShapes: true,
		Checked:    true,
	}, true
}
