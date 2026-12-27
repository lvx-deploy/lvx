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

// Package staginginstance selects CPU-only model-staging workers.
package staginginstance

import (
	"strings"

	"lvx-deploy/internal/defaults"
	"lvx-deploy/internal/types"
)

// Candidates are ordered CPU-only x86_64 instances with 16 vCPUs and 32 GiB RAM.
// Pricing and sustained throughput differ; availability does not imply capacity.
var Candidates = []string{defaults.EC2TempWorkerInstanceTypeModelStaging, "c7i.4xlarge"}

func projectZones(p *types.Project) []string {
	if p == nil || p.Network == nil || p.Network.State.AWS == nil {
		return nil
	}
	var zones []string
	for _, subnet := range p.Network.State.AWS.Foundation.Subnets {
		if subnet.Public && strings.TrimSpace(subnet.ID) != "" {
			if strings.TrimSpace(subnet.AvailabilityZone) == "" {
				return nil
			}
			zones = append(zones, subnet.AvailabilityZone)
		}
	}
	return zones
}
