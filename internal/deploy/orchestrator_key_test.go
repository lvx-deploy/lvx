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

package deploy

import (
	"strings"
	"testing"

	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/state"
)

func TestKeyNeedsDeploy(t *testing.T) {
	tests := []struct {
		name string
		key  types.Key
		want bool
	}{
		{
			name: "create pending",
			key: types.Key{
				OnDeploy: common.ActionCreate,
				Plan:     types.KeyConfig{Name: "api"},
			},
			want: true,
		},
		{
			name: "active noop",
			key: types.Key{
				OnDeploy: common.ActionNoop,
				State:    state.Key{Status: state.KeyStatusActive},
			},
			want: false,
		},
		{
			name: "metadata update",
			key: types.Key{
				OnDeploy: common.ActionUpdate,
				State:    state.Key{Status: state.KeyStatusActive},
			},
			want: true,
		},
		{
			name: "rotate pending",
			key: types.Key{
				OnDeploy: common.ActionRotate,
				State:    state.Key{Status: state.KeyStatusActive},
			},
			want: true,
		},
		{
			name: "error retry",
			key: types.Key{
				State: state.Key{Status: state.KeyStatusError},
			},
			want: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := keyNeedsDeploy(tt.key); got != tt.want {
				t.Fatalf("keyNeedsDeploy() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestKeyNeedsDelete(t *testing.T) {
	key := types.Key{OnDeploy: common.ActionDelete}
	if !keyNeedsDelete(key) {
		t.Fatal("expected delete needed")
	}
}

func TestKeyDeferReason_WaitsOnEndpoint(t *testing.T) {
	o := &Orchestrator{
		Project: &types.Project{
			Endpoints: []types.Endpoint{{
				ID:   "ept-1",
				Plan: types.EndpointConfig{Name: "api"},
				State: state.Endpoint{
					Status:    state.EndpointStatusWaiting,
					WaitingOn: state.EndpointWaitingOnDNSValidation,
				},
			}},
			Keys: []types.Key{{
				Plan: types.KeyConfig{EndpointID: "ept-1", Name: "main"},
			}},
		},
	}
	reason, deferKey := o.keyDeferReason(o.Project.Keys[0])
	if !deferKey {
		t.Fatal("expected defer")
	}
	if reason == "" || !strings.Contains(reason, "waiting on DNS_VALIDATION") {
		t.Fatalf("reason=%q", reason)
	}
}

func TestKeyDeferReason_ActiveEndpoint(t *testing.T) {
	o := &Orchestrator{
		Project: &types.Project{
			Endpoints: []types.Endpoint{{
				ID:    "ept-1",
				State: state.Endpoint{Status: state.EndpointStatusActive},
			}},
			Keys: []types.Key{{
				Plan: types.KeyConfig{EndpointID: "ept-1"},
			}},
		},
	}
	if _, deferKey := o.keyDeferReason(o.Project.Keys[0]); deferKey {
		t.Fatal("active endpoint should not defer key")
	}
}

func TestKeyDeferReasonUsesObservedEndpoint(t *testing.T) {
	endpoint := types.Endpoint{ID: "ept-1", Plan: types.EndpointConfig{Name: "api"}, State: state.Endpoint{Status: state.EndpointStatusActive}}
	observed := endpoint
	observed.State.Status = state.EndpointStatusWaiting
	observed.State.WaitingOn = state.EndpointWaitingOnEndpointDNS
	key := types.Key{Plan: types.KeyConfig{EndpointID: endpoint.ID}}
	o := &Orchestrator{Project: &types.Project{Endpoints: []types.Endpoint{endpoint}}, StateProject: testObserved(&types.Project{Endpoints: []types.Endpoint{observed}})}
	attachTestWorkspace(o, nil)
	reason, deferKey := o.keyDeferReason(key)
	if !deferKey || !strings.Contains(reason, "ENDPOINT_DNS") {
		t.Fatalf("defer=%v reason=%q, want observed endpoint wait", deferKey, reason)
	}
}
