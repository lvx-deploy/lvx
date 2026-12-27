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

package types

import (
	"testing"

	"lvx-deploy/internal/types/common"
)

func TestEdgeDeployNeeded_UpdateOnReadyEdge(t *testing.T) {
	n := &Network{
		Plan: NetworkConfig{
			Edge: NetworkEdgeConfig{
				Enabled:  true,
				OnDeploy: common.ActionUpdate,
			},
		},
		State: NetworkState{Status: NetworkStatusReady},
	}
	if !n.EdgeDeployNeeded() {
		t.Fatal("expected edge deploy needed for UPDATE on READY network")
	}
}

func TestEdgeDeployNeeded_UpdateIgnoredWhenEdgeDisabled(t *testing.T) {
	n := &Network{
		Plan: NetworkConfig{
			Edge: NetworkEdgeConfig{
				Enabled:  false,
				OnDeploy: common.ActionUpdate,
			},
		},
		State: NetworkState{Status: NetworkStatusReady},
	}
	if n.EdgeDeployNeeded() {
		t.Fatal("expected no edge deploy when edge disabled")
	}
}

func TestEdgeDeployNeeded_NoUpdateWithoutOnDeploy(t *testing.T) {
	n := &Network{
		Plan: NetworkConfig{
			Edge: NetworkEdgeConfig{Enabled: true},
		},
		State: NetworkState{Status: NetworkStatusReady},
	}
	if n.EdgeDeployNeeded() {
		t.Fatal("expected no edge deploy without on_deploy on READY network")
	}
}
