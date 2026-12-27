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

package service

import (
	"testing"

	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
)

func TestCanDelete_BlocksWhenLiveEndpointReferencesService(t *testing.T) {
	d := &deleter{}
	srv := &types.Service{ID: "srv-abc12345"}
	project := types.Project{
		Endpoints: []types.Endpoint{{
			ID:   "ept-abc12345",
			Plan: types.EndpointConfig{ServiceID: "srv-abc12345"},
		}},
	}

	ok, reason, blockedBy := d.CanDelete(srv, project)
	if ok {
		t.Fatal("expected CanDelete = false when a live endpoint references the service")
	}
	if reason != "has dependent components" {
		t.Fatalf("reason = %q", reason)
	}
	if blockedBy != 1 {
		t.Fatalf("blockedBy len = %d, want 1", blockedBy)
	}
}

func TestCanDelete_AllowsWhenEndpointMarkedDelete(t *testing.T) {
	d := &deleter{}
	srv := &types.Service{ID: "srv-abc12345"}
	project := types.Project{
		Endpoints: []types.Endpoint{{
			ID:       "ept-abc12345",
			OnDeploy: common.ActionDelete,
			Plan:     types.EndpointConfig{ServiceID: "srv-abc12345"},
		}},
	}

	ok, reason, blockedBy := d.CanDelete(srv, project)
	if !ok {
		t.Fatalf("CanDelete = false, reason=%q blockedBy=%v", reason, blockedBy)
	}
}
