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

package deploycommand

import (
	"testing"

	"lvx-deploy/internal/planner"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
)

func TestShouldWarnNetworkEdgeDNS(t *testing.T) {
	t.Parallel()

	edge := func(action common.Action) *types.Network {
		return &types.Network{Plan: types.NetworkConfig{
			Edge: types.NetworkEdgeConfig{OnDeploy: action},
		}}
	}

	tests := []struct {
		name string
		diff *planner.DiffResult
		want bool
	}{
		{name: "nil diff"},
		{name: "no edge create", diff: &planner.DiffResult{}},
		{
			name: "first edge with foundation",
			diff: &planner.DiffResult{Network: planner.NetworkDiff{
				ToCreateFoundation: edge(common.ActionCreate),
				ToCreateEdge:       edge(common.ActionCreate),
			}},
		},
		{
			name: "edge create on existing foundation",
			diff: &planner.DiffResult{Network: planner.NetworkDiff{
				ToCreateEdge: edge(common.ActionCreate),
			}},
			want: true,
		},
		{
			name: "edge delete and recreate",
			diff: &planner.DiffResult{Network: planner.NetworkDiff{
				ToCreateEdge: edge(common.ActionUpdate),
				ToDeleteEdge: edge(common.ActionUpdate),
			}},
			want: true,
		},
		{
			name: "in-place edge update",
			diff: &planner.DiffResult{Network: planner.NetworkDiff{
				ToCreateEdge: edge(common.ActionUpdate),
			}},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := shouldWarnNetworkEdgeDNS(tt.diff); got != tt.want {
				t.Fatalf("shouldWarnNetworkEdgeDNS() = %v, want %v", got, tt.want)
			}
		})
	}
}
