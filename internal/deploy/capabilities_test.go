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
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
	"strings"
	"testing"
)

type networkOnlyProvider struct{}

func (networkOnlyProvider) Name() string { return "network-only" }

var _ CloudProvider = networkOnlyProvider{}

type emptyStorageProvider struct{}

func (emptyStorageProvider) Name() string { return "empty-storage" }
func (emptyStorageProvider) EnsureProjectStagingBucket(context.Context) (string, string, error) {
	return "", "", nil
}

func (networkOnlyProvider) NetworkDeployer(types.Network) NetworkDeployer { return nil }

func TestRequireCapabilityAcceptsOnlySupportedOperations(t *testing.T) {
	provider := networkOnlyProvider{}
	if _, err := requireCapability[NetworkProvider](provider, "network"); err != nil {
		t.Fatal(err)
	}
	if _, err := requireCapability[EndpointProvider](provider, "endpoints"); err == nil || !strings.Contains(err.Error(), "endpoints") {
		t.Fatalf("err=%v", err)
	}
	if _, err := requireCapability[NetworkProvider](nil, "network"); err == nil {
		t.Fatal("nil provider accepted")
	}
}

func TestMinimalProviderFailsOnlyWhenCapabilityIsNeeded(t *testing.T) {
	o, err := NewOrchestrator(&plan.Project{}, &state.Project{})
	if err != nil {
		t.Fatal(err)
	}
	o.RegisterProvider(common.ProviderAWS, networkOnlyProvider{})
	if _, err := o.providerForService(types.Service{}); err == nil || !strings.Contains(err.Error(), "service deployment") {
		t.Fatalf("service error=%v", err)
	}
	if _, err := o.providerForEndpoint(types.Service{}); err == nil || !strings.Contains(err.Error(), "endpoint deployment") {
		t.Fatalf("endpoint error=%v", err)
	}
	if err := o.reconcileStaging(context.Background()); err != nil {
		t.Fatalf("no-storage reconcile: %v", err)
	}
	o.StateProject.Provider.AWS = &state.ProviderAWS{Storage: state.Storage{BucketName: "bucket"}}
	if err := o.reconcileStaging(context.Background()); err == nil || !strings.Contains(err.Error(), "staging reconciliation") {
		t.Fatalf("staging error=%v", err)
	}
}

func TestProjectStorageRejectsEmptySuccess(t *testing.T) {
	o, err := NewOrchestrator(&plan.Project{}, &state.Project{})
	if err != nil {
		t.Fatal(err)
	}
	o.RegisterProvider(common.ProviderAWS, emptyStorageProvider{})
	if err := o.deployProjectStorage(context.Background()); err == nil || !strings.Contains(err.Error(), "empty project staging bucket") {
		t.Fatalf("error=%v", err)
	}
}

func TestRequireCapabilityRejectsTypedNil(t *testing.T) {
	var provider *networkOnlyProvider
	if _, err := requireCapability[NetworkProvider](provider, "network"); err == nil {
		t.Fatal("typed nil provider accepted")
	}
}

func TestNetworkAuditRejectsNilDeployer(t *testing.T) {
	o, err := NewOrchestrator(&plan.Project{}, &state.Project{})
	if err != nil {
		t.Fatal(err)
	}
	o.Project.Network = &types.Network{Plan: types.NetworkConfig{Foundation: types.NetworkFoundationConfig{Enabled: true, CIDR: "10.0.0.0/16"}}}
	o.RegisterProvider(common.ProviderAWS, networkOnlyProvider{})
	if _, err := AuditNetworkFoundation(context.Background(), o); err == nil || !strings.Contains(err.Error(), "no network deployer") {
		t.Fatalf("error=%v", err)
	}
}

func TestMissingProviderFailsForRequiredWork(t *testing.T) {
	o, err := NewOrchestrator(&plan.Project{}, &state.Project{})
	if err != nil {
		t.Fatal(err)
	}
	if err := o.deployProjectStorage(context.Background()); err == nil || !strings.Contains(err.Error(), "provider not initialized") {
		t.Fatalf("storage error=%v", err)
	}
	if err := o.reconcileStaging(context.Background()); err != nil {
		t.Fatalf("empty state should not need staging: %v", err)
	}
	o.StateProject.Provider.AWS = &state.ProviderAWS{Storage: state.Storage{BucketName: "bucket"}}
	if err := o.reconcileStaging(context.Background()); err == nil || !strings.Contains(err.Error(), "provider not initialized") {
		t.Fatalf("staging error=%v", err)
	}
	o.Project.Network = &types.Network{Plan: types.NetworkConfig{Foundation: types.NetworkFoundationConfig{Enabled: true, CIDR: "10.0.0.0/16"}}}
	if _, err := AuditNetworkFoundation(context.Background(), o); err == nil || !strings.Contains(err.Error(), "provider not initialized") {
		t.Fatalf("network error=%v", err)
	}
}
