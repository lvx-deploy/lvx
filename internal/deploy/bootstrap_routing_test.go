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
	"testing"

	"lvx-deploy/internal/defaults"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/state"
)

func TestServiceBootstrapListenerRulePath(t *testing.T) {
	got := ServiceBootstrapListenerRulePath("srv-abc")
	if got != defaults.ServiceBootstrapHTTPPath("srv-abc") {
		t.Fatalf("path = %q", got)
	}
	if ServiceBootstrapListenerRulePath("") != "" {
		t.Fatal("expected empty path for empty service id")
	}
}

func TestServiceHasHTTPListenerRouting_Empty(t *testing.T) {
	project := types.Project{
		Services: []types.Service{{ID: "srv-1"}},
	}
	if ServiceHasHTTPListenerRouting(nil, project, "srv-1", nil) {
		t.Fatal("expected no HTTP routing without endpoints")
	}
}

func TestServiceHasHTTPListenerRouting_PendingHTTPEndpoint(t *testing.T) {
	bootstrapping := map[string]struct{}{"srv-1": {}}
	project := types.Project{
		Endpoints: []types.Endpoint{{
			ID:       "ept-1",
			OnDeploy: common.ActionCreate,
			Plan:     types.EndpointConfig{ServiceID: "srv-1"},
		}},
	}
	if !ServiceHasHTTPListenerRouting(nil, project, "srv-1", bootstrapping) {
		t.Fatal("pending HTTP endpoint for bootstrapping service should count as routing")
	}
}

func TestServiceHasHTTPListenerRouting_WiredHTTPEndpoint(t *testing.T) {
	net := networkWithEdge(testListenerNew, testALBNewDNS)
	ept := httpEndpoint(testListenerNew, testRuleOld, testALBNewDNS)
	project := types.Project{
		Endpoints: []types.Endpoint{ept},
	}
	if !ServiceHasHTTPListenerRouting(net, project, "srv-1", nil) {
		t.Fatal("HTTP endpoint wired to current edge should count as routing")
	}
}

func TestServiceHasHTTPListenerRouting_StaleEndpointDoesNotCount(t *testing.T) {
	net := networkWithEdge(testListenerNew, testALBNewDNS)
	ept := httpEndpoint(testListenerOld, testRuleOld, testALBOldDNS)
	project := types.Project{
		Endpoints: []types.Endpoint{ept},
	}
	if ServiceHasHTTPListenerRouting(net, project, "srv-1", nil) {
		t.Fatal("stale HTTP endpoint must not count as routing without a pending rewire")
	}
}

func TestServiceHasHTTPListenerRouting_StaleEndpointCountsWhenRewirePending(t *testing.T) {
	bootstrapping := map[string]struct{}{"srv-1": {}}
	net := networkWithEdge(testListenerNew, testALBNewDNS)
	ept := httpEndpoint(testListenerOld, testRuleOld, testALBOldDNS)
	project := types.Project{
		Endpoints: []types.Endpoint{ept},
	}
	if !ServiceHasHTTPListenerRouting(net, project, "srv-1", bootstrapping) {
		t.Fatal("stale endpoint linked to bootstrapping service should count via pending rewire")
	}
}

func TestServiceHasHTTPListenerRouting_HTTPSOnlyDoesNotCount(t *testing.T) {
	bootstrapping := map[string]struct{}{"srv-1": {}}
	project := types.Project{
		Endpoints: []types.Endpoint{{
			ID:       "ept-1",
			OnDeploy: common.ActionCreate,
			Plan:     types.EndpointConfig{ServiceID: "srv-1", Hostname: "api.example.com"},
		}},
	}
	if ServiceHasHTTPListenerRouting(nil, project, "srv-1", bootstrapping) {
		t.Fatal("HTTPS-only pending endpoint must not count as HTTP routing")
	}
}

func TestServiceNeedsBootstrapListenerRule(t *testing.T) {
	bootstrapping := map[string]struct{}{"srv-1": {}}
	srv := types.Service{
		ID:    "srv-1",
		State: types.ServiceState{Status: state.ServiceStatusDeploying},
	}
	project := types.Project{Services: []types.Service{srv}}

	if !ServiceNeedsBootstrapListenerRule(nil, project, srv, bootstrapping) {
		t.Fatal("endpoint-less DEPLOYING service should need bootstrap rule")
	}

	active := srv
	active.State.Status = state.ServiceStatusActive
	if ServiceNeedsBootstrapListenerRule(nil, project, active, bootstrapping) {
		t.Fatal("ACTIVE service should not need bootstrap rule via this helper")
	}

	withEpt := types.Project{
		Services: []types.Service{srv},
		Endpoints: []types.Endpoint{{
			ID:       "ept-1",
			OnDeploy: common.ActionCreate,
			Plan:     types.EndpointConfig{ServiceID: "srv-1"},
		}},
	}
	if ServiceNeedsBootstrapListenerRule(nil, withEpt, srv, bootstrapping) {
		t.Fatal("service with pending HTTP endpoint should not need bootstrap rule")
	}
}

func TestServiceNeedsBootstrapListenerRule_StaleActiveEndpoint(t *testing.T) {
	bootstrapping := map[string]struct{}{"srv-1": {}}
	net := networkWithEdge(testListenerNew, testALBNewDNS)
	srv := types.Service{
		ID:    "srv-1",
		State: types.ServiceState{Status: state.ServiceStatusDeploying},
	}
	project := types.Project{
		Services:  []types.Service{srv},
		Endpoints: []types.Endpoint{httpEndpoint(testListenerOld, testRuleOld, testALBOldDNS)},
	}
	if ServiceNeedsBootstrapListenerRule(net, project, srv, bootstrapping) {
		t.Fatal("stale ACTIVE endpoint should rewire on current edge instead of ephemeral bootstrap rule")
	}
}
