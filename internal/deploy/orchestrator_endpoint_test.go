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
	"context"
	"lvx-deploy/internal/deploy/render"
	"testing"

	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/state"
)

func TestEndpointNeedsDeploy(t *testing.T) {
	tests := []struct {
		name string
		ept  types.Endpoint
		want bool
	}{
		{
			name: "create with empty status",
			ept:  types.Endpoint{OnDeploy: common.ActionCreate},
			want: true,
		},
		{
			name: "active skipped",
			ept: types.Endpoint{
				OnDeploy: common.ActionCreate,
				State: state.Endpoint{
					Status: state.EndpointStatusActive,
					AWS:    &state.EndpointAWS{URL: "http://alb.example.com"},
				},
			},
			want: false,
		},
		{
			name: "error retries",
			ept: types.Endpoint{
				OnDeploy: common.ActionCreate,
				State:    state.Endpoint{Status: state.EndpointStatusError},
			},
			want: true,
		},
		{
			name: "waiting retries",
			ept: types.Endpoint{
				OnDeploy: common.ActionCreate,
				State:    state.Endpoint{Status: state.EndpointStatusWaiting},
			},
			want: true,
		},
		{
			name: "delete not deploy",
			ept:  types.Endpoint{OnDeploy: common.ActionDelete},
			want: false,
		},
		{
			name: "metadata update",
			ept: types.Endpoint{
				OnDeploy: common.ActionUpdate,
				State:    state.Endpoint{Status: state.EndpointStatusActive},
			},
			want: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := endpointNeedsDeploy(tt.ept); got != tt.want {
				t.Fatalf("endpointNeedsDeploy()=%v, want %v", got, tt.want)
			}
		})
	}
}

func TestUpdateEndpointStateAfterDeploy(t *testing.T) {
	stateProject := testObserved(&types.Project{})
	o := &Orchestrator{
		Project: &types.Project{
			Endpoints: []types.Endpoint{{
				ID:       "ept-1",
				OnDeploy: common.ActionCreate,
				Plan:     types.EndpointConfig{Name: "ep", ServiceID: "srv-1", PathPrefix: "/"},
			}},
		},
		StateProject: stateProject,
		journal:      NewJournalWriter(stateProject),
		renderer:     render.NewRendererWithWriter(ioDiscard{}),
	}
	attachTestWorkspace(o, nil)

	deployment := &EndpointDeployment{
		EndpointID:      "ept-1",
		URL:             "http://alb.example.com",
		ListenerARN:     "arn:listener",
		ListenerRuleARN: "arn:rule",
		TargetGroupARN:  "arn:tg",
		TargetHostname:  "alb.example.com",
		PathPrefix:      "/",
		CreatedAt:       "2026-01-01T00:00:00Z",
		UpdatedAt:       "2026-01-01T00:00:01Z",
	}

	o.updateEndpointStateAfterDeploy(0, o.Project.Endpoints[0], deployment)

	if o.Project.Endpoints[0].OnDeploy != "" {
		t.Fatalf("expected on_deploy cleared, got %q", o.Project.Endpoints[0].OnDeploy)
	}
	if o.Project.Endpoints[0].State.Status != state.EndpointStatusActive {
		t.Fatalf("status=%q", o.Project.Endpoints[0].State.Status)
	}
	if o.Project.Endpoints[0].State.AWS == nil || o.Project.Endpoints[0].State.AWS.URL != deployment.URL {
		t.Fatalf("url not persisted")
	}
	if len(o.StateProject.Endpoints) != 1 {
		t.Fatalf("state endpoints=%d", len(o.StateProject.Endpoints))
	}
}

func TestUpdateEndpointStateAfterWaiting(t *testing.T) {
	stateProject := testObserved(&types.Project{})
	o := &Orchestrator{
		Project: &types.Project{
			Endpoints: []types.Endpoint{{
				ID:       "ept-1",
				OnDeploy: common.ActionCreate,
				Plan:     types.EndpointConfig{Name: "ep", ServiceID: "srv-1", Hostname: "api.example.com"},
			}},
		},
		StateProject: stateProject,
		journal:      NewJournalWriter(stateProject),
		renderer:     render.NewRendererWithWriter(ioDiscard{}),
	}
	attachTestWorkspace(o, nil)

	deployment := &EndpointDeployment{
		EndpointID:     "ept-1",
		Hostname:       "api.example.com",
		CertificateARN: "arn:cert",
		WaitingOn:      state.EndpointWaitingOnDNSValidation,
		Status:         state.EndpointStatusWaiting,
		DNSInstructions: &EndpointDNSInstructions{
			Kind:        string(state.EndpointWaitingOnDNSValidation),
			RecordType:  "CNAME",
			RecordName:  "_acm.api.example.com",
			RecordValue: "_validate.acm",
		},
		CreatedAt: "2026-01-01T00:00:00Z",
		UpdatedAt: "2026-01-01T00:00:01Z",
	}

	o.updateEndpointStateAfterWaiting(0, o.Project.Endpoints[0], deployment)

	if o.Project.Endpoints[0].OnDeploy != common.ActionCreate {
		t.Fatalf("on_deploy should remain CREATE while WAITING, got %q", o.Project.Endpoints[0].OnDeploy)
	}
	if o.Project.Endpoints[0].State.Status != state.EndpointStatusWaiting {
		t.Fatalf("status=%q", o.Project.Endpoints[0].State.Status)
	}
	if o.Project.Endpoints[0].State.WaitingOn != state.EndpointWaitingOnDNSValidation {
		t.Fatalf("waiting_on=%q", o.Project.Endpoints[0].State.WaitingOn)
	}
	if o.Project.Endpoints[0].State.AWS == nil || o.Project.Endpoints[0].State.AWS.CertificateARN != "arn:cert" {
		t.Fatal("certificate ARN not persisted")
	}
}

func TestUpdateEndpointStateAfterDeploy_ClearsWaiting(t *testing.T) {
	stateProject := testObserved(&types.Project{
		Endpoints: []types.Endpoint{{
			ID: "ept-1",
			State: state.Endpoint{
				Status:    state.EndpointStatusWaiting,
				WaitingOn: state.EndpointWaitingOnEndpointDNS,
			},
		}},
	})
	o := &Orchestrator{
		Project: &types.Project{
			Endpoints: []types.Endpoint{{
				ID:       "ept-1",
				OnDeploy: common.ActionCreate,
				Plan:     types.EndpointConfig{Name: "ep", ServiceID: "srv-1", Hostname: "api.example.com"},
				State: state.Endpoint{
					Status:    state.EndpointStatusWaiting,
					WaitingOn: state.EndpointWaitingOnEndpointDNS,
				},
			}},
		},
		StateProject: stateProject,
		journal:      NewJournalWriter(stateProject),
		renderer:     render.NewRendererWithWriter(ioDiscard{}),
	}
	attachTestWorkspace(o, nil)

	deployment := &EndpointDeployment{
		EndpointID: "ept-1",
		URL:        "https://api.example.com",
		Hostname:   "api.example.com",
		Status:     state.EndpointStatusActive,
		CreatedAt:  "2026-01-01T00:00:00Z",
		UpdatedAt:  "2026-01-01T00:00:01Z",
	}
	o.updateEndpointStateAfterDeploy(0, o.Project.Endpoints[0], deployment)
	if o.Project.Endpoints[0].State.WaitingOn != "" {
		t.Fatalf("waiting_on should clear on ACTIVE, got %q", o.Project.Endpoints[0].State.WaitingOn)
	}
	if o.Project.Endpoints[0].OnDeploy != "" {
		t.Fatalf("on_deploy should clear on ACTIVE")
	}
}

func TestHostnameUsedByOtherLiveEndpoints(t *testing.T) {
	peers := []types.Endpoint{
		{ID: "ept-1", Plan: types.EndpointConfig{Hostname: "api.example.com"}, OnDeploy: common.ActionDelete},
		{ID: "ept-2", Plan: types.EndpointConfig{Hostname: "api.example.com"}},
		{ID: "ept-3", Plan: types.EndpointConfig{Hostname: "other.example.com"}},
	}
	if hostnameUsedByOtherLiveEndpoints("api.example.com", "ept-1", peers) != true {
		t.Fatal("ept-2 still uses hostname")
	}
	if hostnameUsedByOtherLiveEndpoints("api.example.com", "ept-2", peers) {
		t.Fatal("only deleting peer remains; should release")
	}
	if hostnameUsedByOtherLiveEndpoints("missing.example.com", "ept-1", peers) {
		t.Fatal("unused hostname")
	}
}

func TestUpdateEndpointStateAfterDeleteSuccess(t *testing.T) {
	stateProject := testObserved(&types.Project{
		Endpoints: []types.Endpoint{
			{ID: "ept-1"},
			{ID: "ept-2"},
		},
	})
	o := &Orchestrator{
		Project: &types.Project{
			Endpoints: []types.Endpoint{
				{ID: "ept-1", OnDeploy: common.ActionDelete},
				{ID: "ept-2"},
			},
		},
		StateProject: stateProject,
		renderer:     render.NewRendererWithWriter(ioDiscard{}),
	}
	attachTestWorkspace(o, nil)
	o.updateEndpointStateAfterDeleteSuccess("ept-1")
	o.updatePlanAfterEndpointDeleteSuccess(map[string]struct{}{"ept-1": {}})
	if len(o.StateProject.Endpoints) != 1 || o.StateProject.Endpoints[0].ID != "ept-2" {
		t.Fatalf("state=%+v", o.StateProject.Endpoints)
	}
	if len(o.Project.Endpoints) != 1 || o.Project.Endpoints[0].ID != "ept-2" {
		t.Fatalf("plan=%+v", o.Project.Endpoints)
	}
}

func TestApplyEndpointMetadataUpdate(t *testing.T) {
	stateProject := testObserved(&types.Project{
		Endpoints: []types.Endpoint{{
			ID: "ept-1",
			State: state.Endpoint{
				Status: state.EndpointStatusActive,
				AWS:    &state.EndpointAWS{URL: "http://alb.example.com"},
			},
		}},
	})
	o := &Orchestrator{
		Project: &types.Project{
			Endpoints: []types.Endpoint{{
				ID:       "ept-1",
				OnDeploy: common.ActionUpdate,
				Plan:     types.EndpointConfig{Name: "renamed"},
				State: state.Endpoint{
					Status: state.EndpointStatusActive,
					AWS:    &state.EndpointAWS{URL: "http://alb.example.com"},
				},
			}},
		},
		StateProject: stateProject,
		renderer:     render.NewRendererWithWriter(ioDiscard{}),
	}
	attachTestWorkspace(o, nil)
	if err := o.applyEndpointMetadataUpdate(0, o.Project.Endpoints[0]); err != nil {
		t.Fatalf("update: %v", err)
	}
	if o.Project.Endpoints[0].OnDeploy != "" {
		t.Fatalf("on_deploy=%q", o.Project.Endpoints[0].OnDeploy)
	}
}

func TestEndpointNeedsBootstrapRoutingWire(t *testing.T) {
	bootstrapping := map[string]struct{}{"srv-1": {}}
	net := networkWithEdge(testListenerNew, testALBNewDNS)

	httpPending := types.Endpoint{
		ID:       "ept-1",
		OnDeploy: common.ActionCreate,
		Plan:     types.EndpointConfig{ServiceID: "srv-1"},
	}
	if !endpointNeedsBootstrapRoutingWire(net, httpPending, bootstrapping) {
		t.Fatal("expected HTTP endpoint linked to bootstrapping service")
	}

	httpsPending := types.Endpoint{
		ID:       "ept-2",
		OnDeploy: common.ActionCreate,
		Plan:     types.EndpointConfig{ServiceID: "srv-1", Hostname: "api.example.com"},
	}
	if endpointNeedsBootstrapRoutingWire(net, httpsPending, bootstrapping) {
		t.Fatal("HTTPS endpoints must wait for certificate steps before bootstrap routing")
	}

	wired := httpEndpoint(testListenerNew, testRuleOld, testALBNewDNS)
	wired.ID = "ept-3"
	wired.OnDeploy = common.ActionCreate
	if endpointNeedsBootstrapRoutingWire(net, wired, bootstrapping) {
		t.Fatal("endpoints wired to current edge should be skipped")
	}

	staleActive := httpEndpoint(testListenerOld, testRuleOld, testALBOldDNS)
	staleActive.ID = "ept-stale"
	if !endpointNeedsBootstrapRoutingWire(net, staleActive, bootstrapping) {
		t.Fatal("stale ACTIVE endpoint linked to bootstrapping service should rewire")
	}

	otherService := types.Endpoint{
		ID:       "ept-4",
		OnDeploy: common.ActionCreate,
		Plan:     types.EndpointConfig{ServiceID: "srv-2"},
	}
	if endpointNeedsBootstrapRoutingWire(net, otherService, bootstrapping) {
		t.Fatal("endpoint for non-bootstrapping service should be skipped")
	}
}

func TestEndpointNeedsDeploy_MissingURL(t *testing.T) {
	ept := types.Endpoint{
		State: state.Endpoint{
			Status: state.EndpointStatusActive,
			AWS: &state.EndpointAWS{
				ListenerRuleARN: "arn:rule",
				TargetHostname:  "alb.example.com",
			},
		},
	}
	if !endpointNeedsDeploy(ept) {
		t.Fatal("ACTIVE endpoint with empty URL should redeploy to record URL")
	}
}

func TestShouldReleaseEndpointCertificate(t *testing.T) {
	o := &Orchestrator{
		Project: &types.Project{
			Endpoints: []types.Endpoint{
				{
					ID:       "ept-1",
					OnDeploy: common.ActionDelete,
					Plan:     types.EndpointConfig{Hostname: "api.example.com"},
					State:    state.Endpoint{AWS: &state.EndpointAWS{CertificateARN: "arn:cert"}},
				},
				{
					ID:   "ept-2",
					Plan: types.EndpointConfig{Hostname: "api.example.com"},
				},
			},
		},
		StateProject: testObserved(&types.Project{}),
	}
	attachTestWorkspace(o, nil)
	if o.shouldReleaseEndpointCertificate(o.Project.Endpoints[0]) {
		t.Fatal("shared hostname must not release")
	}
	o.Project.Endpoints[1].OnDeploy = common.ActionDelete
	if !o.shouldReleaseEndpointCertificate(o.Project.Endpoints[0]) {
		t.Fatal("last deleting user should release")
	}
}

type stubEndpointDeployer struct{}

func (stubEndpointDeployer) Deploy(context.Context, *NetworkDeployment) (*EndpointDeployment, error) {
	return nil, nil
}

func (stubEndpointDeployer) Delete(context.Context, *EndpointDeployment) error {
	return nil
}

type stubEndpointCloudProvider struct {
	stubCloudProvider
}

func (stubEndpointCloudProvider) EndpointDeployer(types.Endpoint, types.Service) EndpointDeployer {
	return stubEndpointDeployer{}
}

func TestDeleteEndpointsMultiple(t *testing.T) {
	stateProject := testObserved(&types.Project{
		Endpoints: []types.Endpoint{
			{ID: "ept-1", State: state.Endpoint{Status: state.EndpointStatusActive}},
			{ID: "ept-2", State: state.Endpoint{Status: state.EndpointStatusActive}},
		},
	})
	o := &Orchestrator{
		Project: &types.Project{
			Endpoints: []types.Endpoint{
				{ID: "ept-1", OnDeploy: common.ActionDelete, Plan: types.EndpointConfig{Name: "a", ServiceID: "srv-1"}},
				{ID: "ept-2", OnDeploy: common.ActionDelete, Plan: types.EndpointConfig{Name: "b", ServiceID: "srv-1"}},
			},
			Services: []types.Service{{ID: "srv-1", Plan: types.ServiceConfig{Name: "srv"}}},
		},
		StateProject: stateProject,
		Providers: map[common.Provider]CloudProvider{
			common.ProviderAWS: stubEndpointCloudProvider{},
		},
		journal:  NewJournalWriter(stateProject),
		renderer: render.NewRendererWithWriter(ioDiscard{}),
	}
	attachTestWorkspace(o, nil)

	if err := o.deleteEndpoints(context.Background()); err != nil {
		t.Fatalf("deleteEndpoints: %v", err)
	}
	if len(o.Project.Endpoints) != 0 {
		t.Fatalf("plan endpoints=%d want 0", len(o.Project.Endpoints))
	}
	if len(o.StateProject.Endpoints) != 0 {
		t.Fatalf("state endpoints=%d want 0", len(o.StateProject.Endpoints))
	}
}

// ioDiscard is a tiny writer for renderer construction in tests.
type ioDiscard struct{}

func (ioDiscard) Write(p []byte) (int, error) { return len(p), nil }
