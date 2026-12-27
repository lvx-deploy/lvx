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
	"lvx-deploy/internal/types/state"
)

func TestFoundationDeployNeeded_DisabledFoundationWithoutState(t *testing.T) {
	t.Parallel()
	n := &Network{
		Plan: NetworkConfig{
			Foundation: NetworkFoundationConfig{
				Enabled:   false,
				CIDR:      "10.77.0.0/16",
				ZoneCount: 2,
			},
		},
	}
	if n.FoundationDeployNeeded() {
		t.Fatal("expected disabled foundation without state to skip deploy")
	}
}

func TestFoundationDeployNeeded_EnabledFoundationWithoutState(t *testing.T) {
	t.Parallel()
	n := &Network{
		Plan: NetworkConfig{
			Foundation: NetworkFoundationConfig{
				Enabled:   true,
				OnDeploy:  common.ActionCreate,
				CIDR:      "10.77.0.0/16",
				ZoneCount: 2,
			},
		},
	}
	if !n.FoundationDeployNeeded() {
		t.Fatal("expected enabled foundation without state to need deploy")
	}
}

func TestFoundationDeployNeeded_DeleteIntent(t *testing.T) {
	t.Parallel()
	n := &Network{
		Plan: NetworkConfig{
			Foundation: NetworkFoundationConfig{
				Enabled:   true,
				OnDeploy:  common.ActionDelete,
				CIDR:      "10.77.0.0/16",
				ZoneCount: 2,
			},
		},
		State: NetworkState{Status: state.NetworkStatusReady},
	}
	if n.FoundationDeployNeeded() {
		t.Fatal("expected delete intent to skip foundation deploy")
	}
}
