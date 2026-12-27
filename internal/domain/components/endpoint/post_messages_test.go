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

	"lvx-deploy/internal/clioutput"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
)

func TestEndpointPostMessages_NoHostname(t *testing.T) {
	msgs := endpointPostMessages(types.Endpoint{
		ID:   "ept-abc123",
		Plan: types.EndpointConfig{Name: "tinyedp"},
	}, false)
	if len(msgs) != 2 {
		t.Fatalf("expected two messages, got %d", len(msgs))
	}
	if msgs[0].Code != clioutput.WarnEndpointNoHostname {
		t.Fatalf("unexpected message code %q", msgs[0].Code)
	}
	if !strings.Contains(msgs[0].Details, "Endpoint tinyedp") {
		t.Fatalf("expected endpoint ref in details, got %q", msgs[0].Details)
	}
	if msgs[1].Code != clioutput.InfoEndpointAuthRequiredHint {
		t.Fatalf("unexpected auth hint code %q", msgs[1].Code)
	}
	if !strings.Contains(msgs[1].Details, "Endpoint tinyedp") {
		t.Fatalf("expected endpoint ref in auth hint, got %q", msgs[1].Details)
	}
}

func TestEndpointPostMessages_CustomHostname(t *testing.T) {
	msgs := endpointPostMessages(types.Endpoint{
		ID:   "ept-1",
		Plan: types.EndpointConfig{Name: "api", Hostname: "api.example.com"},
	}, false)
	if len(msgs) != 2 {
		t.Fatalf("expected two messages, got %d", len(msgs))
	}
	if msgs[0].Code != clioutput.InfoEndpointCustomHostnameHint {
		t.Fatalf("unexpected message code %q", msgs[0].Code)
	}
	if !strings.Contains(msgs[0].Details, "Endpoint api") {
		t.Fatalf("expected endpoint ref in details, got %q", msgs[0].Details)
	}
	if !strings.Contains(msgs[0].Details, "api.example.com") {
		t.Fatalf("expected hostname in details, got %q", msgs[0].Details)
	}
	if !strings.Contains(msgs[0].Details, "DNS records required for HTTPS") {
		t.Fatalf("expected DNS hint in details, got %q", msgs[0].Details)
	}
	if msgs[1].Code != clioutput.InfoEndpointAuthRequiredHint {
		t.Fatalf("unexpected auth hint code %q", msgs[1].Code)
	}
}

func TestEndpointPostMessages_Public(t *testing.T) {
	msgs := endpointPostMessages(types.Endpoint{
		Plan: types.EndpointConfig{Name: "open", RequireAuth: new(false)},
	}, false)
	if len(msgs) != 2 {
		t.Fatalf("expected two messages, got %d", len(msgs))
	}
	if msgs[1].Code != clioutput.InfoEndpointPublicHint {
		t.Fatalf("unexpected public hint code %q", msgs[1].Code)
	}
	if !strings.Contains(msgs[1].Details, "Endpoint open") {
		t.Fatalf("expected endpoint ref in public hint, got %q", msgs[1].Details)
	}
	if !strings.Contains(msgs[1].Details, "not recommended for production") {
		t.Fatalf("expected public security warning in details, got %q", msgs[1].Details)
	}
}

func TestEditPostMessages_ServiceRetargetHint(t *testing.T) {
	h := &Handler{}
	endpoint := types.Endpoint{
		ID:   "ept-1",
		Plan: types.EndpointConfig{Name: "public", ServiceID: "srv-new"},
	}
	msgs := h.EditPostMessages(nil, endpoint, &EndpointEditOptions{ServiceSet: true})
	found := false
	for _, msg := range msgs {
		if msg.Code == clioutput.InfoEndpointServiceRetargetHint {
			found = true
			if !strings.Contains(msg.Details, "Endpoint public") {
				t.Fatalf("expected endpoint ref in retarget hint, got %q", msg.Details)
			}
		}
	}
	if !found {
		t.Fatal("expected service retarget hint when --service was set")
	}
}

func TestEditPostMessages_ExistingKeySuppressesCreateKeyHint(t *testing.T) {
	h := &Handler{}
	endpoint := types.Endpoint{
		ID:   "ept-1",
		Plan: types.EndpointConfig{Name: "protected"},
	}
	project := &types.Project{Keys: []types.Key{{
		ID:   "key-1",
		Plan: types.KeyConfig{EndpointID: endpoint.ID},
	}}}

	msgs := h.EditPostMessages(project, endpoint, &EndpointEditOptions{})
	for _, msg := range msgs {
		if msg.Code == clioutput.InfoEndpointAuthRequiredHint {
			t.Fatalf("existing endpoint key should suppress create-key hint: %+v", msgs)
		}
	}
}

func TestEditPostMessages_PlannedKeyDeleteShowsCreateKeyHint(t *testing.T) {
	h := &Handler{}
	endpoint := types.Endpoint{
		ID:   "ept-1",
		Plan: types.EndpointConfig{Name: "protected"},
	}
	project := &types.Project{Keys: []types.Key{{
		ID:       "key-1",
		OnDeploy: common.ActionDelete,
		Plan:     types.KeyConfig{EndpointID: endpoint.ID},
	}}}

	msgs := h.EditPostMessages(project, endpoint, &EndpointEditOptions{})
	found := false
	for _, msg := range msgs {
		if msg.Code == clioutput.InfoEndpointAuthRequiredHint {
			found = true
		}
	}
	if !found {
		t.Fatalf("planned key deletion should retain create-key hint: %+v", msgs)
	}
}

func TestEndpointPostMessages_Component(t *testing.T) {
	endpoint := &types.Endpoint{
		OnDeploy: common.ActionUpdate,
		ID:       "ept-1",
		Plan:     types.EndpointConfig{Name: "public"},
	}
	msgs := endpointPostMessages(*endpoint, false)
	if len(msgs) != 2 {
		t.Fatalf("expected two messages for component, got %d", len(msgs))
	}
}
