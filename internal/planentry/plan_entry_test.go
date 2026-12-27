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

package planentry

import (
	"testing"

	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/plan"
)

func TestServiceEntryShowsEffectiveConcurrencyTarget(t *testing.T) {
	s := types.Service{Plan: types.ServiceConfig{Scaling: plan.ServiceScaling{MinInstances: 1, MaxInstances: 3}}}
	entry := ServiceFromRuntime(s)
	if entry.Scaling.ConcurrencyTarget != 1 || s.Plan.Scaling.ConcurrencyTarget != 0 {
		t.Fatalf("entry target=%v, input target=%v", entry.Scaling.ConcurrencyTarget, s.Plan.Scaling.ConcurrencyTarget)
	}
}

func TestToPlanEntry_EndpointPointer(t *testing.T) {
	endpoint := &types.Endpoint{
		OnDeploy: common.ActionUpdate,
		ID:       "ept-1",
		Plan: types.EndpointConfig{
			Name:        "public",
			ServiceID:   "srv-1",
			Hostname:    "",
			PathPrefix:  "/",
			RequireAuth: new(false),
		},
	}

	entry, ok := ToPlanEntryForAdd(common.ComponentKindEndpoint, endpoint).(plan.Endpoint)
	if !ok {
		t.Fatal("expected plan.Endpoint entry")
	}
	if entry.OnDeploy != common.ActionUpdate {
		t.Fatalf("expected on_deploy UPDATE, got %q", entry.OnDeploy)
	}
	if entry.Name != "public" {
		t.Fatalf("expected name public, got %q", entry.Name)
	}
	if entry.RequiresAuth() {
		t.Fatal("expected anonymous access in plan entry")
	}
}
