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

package endpoint

import (
	"strings"
	"testing"

	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/state"
)

func TestReassignEndpointService(t *testing.T) {
	project := types.Project{
		Services: []types.Service{
			{ID: "srv-old1234", Plan: types.ServiceConfig{Name: "api-v1"}},
			{ID: "srv-new5678", Plan: types.ServiceConfig{Name: "api-v2"}},
			{ID: "srv-doom", Plan: types.ServiceConfig{Name: "retiring"}, OnDeploy: common.ActionDelete},
		},
	}

	endpoint := types.Endpoint{
		ID:   "ept-1",
		Plan: types.EndpointConfig{Name: "public", ServiceID: "srv-old1234"},
	}

	if err := reassignEndpointService(&endpoint, project, "api-v2"); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if endpoint.Plan.ServiceID != "srv-new5678" {
		t.Fatalf("service_id = %q, want srv-new5678", endpoint.Plan.ServiceID)
	}

	if err := reassignEndpointService(&endpoint, project, "srv-new5678"); err == nil {
		t.Fatal("expected error when service unchanged")
	} else if !strings.Contains(err.Error(), "already routes") {
		t.Fatalf("unexpected error: %v", err)
	}

	if err := reassignEndpointService(&endpoint, project, "missing"); err == nil {
		t.Fatal("expected error for unknown service")
	}

	endpoint.State.Status = state.EndpointStatusActive
	endpoint.Plan.ServiceID = "srv-old1234"
	if err := reassignEndpointService(&endpoint, project, "api-v2"); err == nil {
		t.Fatal("expected error when target service has no target group on deployed endpoint")
	} else if !strings.Contains(err.Error(), "not been deployed") {
		t.Fatalf("unexpected error: %v", err)
	}

	endpointUndeployed := types.Endpoint{
		ID:   "ept-pre",
		Plan: types.EndpointConfig{Name: "pre", ServiceID: "srv-old1234"},
	}
	if err := reassignEndpointService(&endpointUndeployed, project, "api-v2"); err != nil {
		t.Fatalf("pre-deploy retarget should allow service without TG: %v", err)
	}

	endpoint.Plan.ServiceID = "srv-old1234"
	if err := reassignEndpointService(&endpoint, project, "retiring"); err == nil {
		t.Fatal("expected error for service planned delete")
	} else if !strings.Contains(err.Error(), "planned for deletion") {
		t.Fatalf("unexpected error: %v", err)
	}
}
