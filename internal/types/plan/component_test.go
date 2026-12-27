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

package plan

import (
	"testing"
	"time"

	"lvx-deploy/internal/types/common"

	"gopkg.in/yaml.v3"
)

func TestComponentYAMLRoundTrip(t *testing.T) {
	updatedAt := time.Date(2026, 8, 13, 12, 0, 0, 0, time.UTC)
	component := Component{
		Name:     "api",
		ID:       "ept-abc12345",
		OnDeploy: common.ActionUpdate,
		Desc:     "public API",
		Meta: common.ComponentMeta{
			CreatedAt: time.Date(2026, 8, 1, 0, 0, 0, 0, time.UTC),
			UpdatedAt: &updatedAt,
		},
	}

	endpoint := Endpoint{
		Component:  component,
		ServiceID:  "srv-abc12345",
		Hostname:   "api.example.com",
		PathPrefix: "/v1",
	}

	data, err := yaml.Marshal(&endpoint)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}

	var decoded Endpoint
	if err := yaml.Unmarshal(data, &decoded); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}

	if decoded.OnDeploy != component.OnDeploy {
		t.Fatalf("on_deploy = %q, want %q", decoded.OnDeploy, component.OnDeploy)
	}
	if decoded.Name != component.Name {
		t.Fatalf("name = %q, want %q", decoded.Name, component.Name)
	}
	if decoded.ID != component.ID {
		t.Fatalf("id = %q, want %q", decoded.ID, component.ID)
	}
	if decoded.Desc != component.Desc {
		t.Fatalf("description = %q, want %q", decoded.Desc, component.Desc)
	}
	if decoded.Meta.CreatedAt != component.Meta.CreatedAt {
		t.Fatalf("meta.created_at = %v, want %v", decoded.Meta.CreatedAt, component.Meta.CreatedAt)
	}
	if decoded.Meta.UpdatedAt == nil || !decoded.Meta.UpdatedAt.Equal(*component.Meta.UpdatedAt) {
		t.Fatalf("meta.updated_at = %v, want %v", decoded.Meta.UpdatedAt, component.Meta.UpdatedAt)
	}
	if decoded.ServiceID != endpoint.ServiceID {
		t.Fatalf("service_id = %q, want %q", decoded.ServiceID, endpoint.ServiceID)
	}
}
