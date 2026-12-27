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

package planpreview

import "lvx-deploy/internal/types/plan"

type networkFoundationBlock struct {
	Foundation plan.NetworkFoundation `yaml:"foundation"`
}

type networkEdgeBlock struct {
	Edge plan.NetworkEdge `yaml:"edge"`
}

// NetworkFoundationPlanSnippet is the network.foundation slice for CLI diffs.
type NetworkFoundationPlanSnippet struct {
	Network networkFoundationBlock `yaml:"network"`
}

// NetworkEdgePlanSnippet is the network.edge slice for CLI diffs.
type NetworkEdgePlanSnippet struct {
	Network networkEdgeBlock `yaml:"network"`
}

// NetworkFoundationSnippet returns a plan diff / mutation snippet with foundation only.
func NetworkFoundationSnippet(f plan.NetworkFoundation) NetworkFoundationPlanSnippet {
	return NetworkFoundationPlanSnippet{
		Network: networkFoundationBlock{Foundation: f},
	}
}

// NetworkEdgeSnippet returns a plan diff / mutation snippet with edge only.
func NetworkEdgeSnippet(e plan.NetworkEdge) NetworkEdgePlanSnippet {
	return NetworkEdgePlanSnippet{
		Network: networkEdgeBlock{Edge: plan.NormalizeNetworkEdge(e)},
	}
}
