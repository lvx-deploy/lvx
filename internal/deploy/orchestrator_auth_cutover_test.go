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
	"errors"
	"io"
	"strings"
	"testing"

	"lvx-deploy/internal/deploy/render"
	"lvx-deploy/internal/repository"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

type cutoverTestProvider struct {
	*recordingAuthSyncProvider
	waitErr      error
	waitService  string
	waitRevision int64
	routingCalls int
	serviceCalls int
}

func (p *cutoverTestProvider) ServiceDeployer(_ types.Service) ServiceDeployer {
	p.serviceCalls++
	return consoleServiceDeployer{provider: &consoleServiceProvider{result: &ServiceDeployment{Resources: map[string]string{types.ResourceKeyServiceBootstrapListenerRule: "new-bootstrap-rule"}}}}
}

func (p *cutoverTestProvider) WaitForServiceAuthRevision(_ context.Context, id, _ string, revision int64) error {
	p.waitService, p.waitRevision = id, revision
	return p.waitErr
}

func (p *cutoverTestProvider) EndpointDeployer(_ types.Endpoint, _ types.Service) EndpointDeployer {
	p.routingCalls++
	return recordingEndpointDeployer{err: errors.New("routing sentinel")}
}

func cutoverTestOrchestrator(t *testing.T) (*Orchestrator, *cutoverTestProvider) {
	t.Helper()
	t.Chdir(t.TempDir())
	svc := func(id, arn string) types.Service {
		return types.Service{ID: id, State: types.ServiceState{DeployJournal: &state.AWSDeployJournal{Resources: map[string]state.AWSDeployResource{types.ResourceKeyServiceTG: {ARN: arn}}}}}
	}
	old, next := svc("old", "old-tg"), svc("new", "new-tg")
	next.State.DeployJournal.Resources[types.ResourceKeyServiceBootstrapListenerRule] = state.AWSDeployResource{ARN: "bootstrap-rule"}
	ept := types.Endpoint{ID: "endpoint", OnDeploy: common.ActionUpdate, Plan: types.EndpointConfig{ServiceID: "new", PathPrefix: "/"}, State: state.Endpoint{Status: state.EndpointStatusActive, AWS: &state.EndpointAWS{TargetGroupARN: "old-tg"}}}
	project := &types.Project{Services: []types.Service{old, next}, Endpoints: []types.Endpoint{ept}, Keys: []types.Key{{ID: "key", Plan: types.KeyConfig{EndpointID: "endpoint"}, State: state.Key{Status: state.KeyStatusActive, AWS: &state.KeyAWS{SecretARN: "secret"}}}}}
	observed := testObserved(&types.Project{Services: []types.Service{old, next}, Endpoints: []types.Endpoint{ept}, StateProvider: state.ProjectProvider{AWS: &state.ProviderAWS{Storage: state.Storage{BucketName: "bucket"}}}})
	project.ID = "prj-abc12345"
	observed.ID = project.ID
	provider := &cutoverTestProvider{recordingAuthSyncProvider: &recordingAuthSyncProvider{}}
	o := &Orchestrator{Project: project, StateProject: observed, Providers: map[common.Provider]CloudProvider{common.ProviderAWS: provider}, renderer: render.NewRendererWithWriter(io.Discard), journal: NewJournalWriter(observed)}
	attachTestWorkspace(o, nil)
	return o, provider
}

func TestPrepareCutoverRetainsOldPolicyAndRequiresAcknowledgement(t *testing.T) {
	o, provider := cutoverTestOrchestrator(t)
	if err := o.reserveEndpointCutovers(); err != nil {
		t.Fatal(err)
	}
	if got := o.StateProject.Endpoints[0].AWS.CutoverPreviousServices; len(got) != 1 || got[0] != "old" {
		t.Fatalf("history = %v", got)
	}
	persisted, err := repository.New().ReadState()
	if err != nil {
		t.Fatal(err)
	}
	if got := persisted.Endpoints[0].AWS.CutoverPreviousServices; len(got) != 1 || got[0] != "old" {
		t.Fatalf("persisted cutover history = %v", got)
	}
	if err := o.reserveEndpointCutovers(); err != nil {
		t.Fatal(err)
	}
	if len(o.StateProject.Endpoints[0].AWS.CutoverPreviousServices) != 1 {
		t.Fatal("retry duplicated history")
	}
	provider.waitErr = errors.New("instance unavailable")
	if err := o.prepareEndpointAuthCutover(context.Background(), o.Project.Endpoints[0]); err == nil {
		t.Fatal("unconfirmed auth policy must block switch")
	}
	if len(provider.calls) != 1 {
		t.Fatalf("sync calls = %d", len(provider.calls))
	}
	for _, service := range []string{"old", "new"} {
		manifest := provider.calls[0].Manifests[service]
		if len(manifest.Endpoints) != 1 || len(manifest.Endpoints[0].Keys) != 1 {
			t.Fatalf("service %s: %+v", service, manifest)
		}
	}
	if provider.waitService != "new" || provider.waitRevision <= 0 {
		t.Fatalf("ack = %s/%d", provider.waitService, provider.waitRevision)
	}
	provider.waitErr = nil
	if err := o.prepareEndpointAuthCutover(context.Background(), o.Project.Endpoints[0]); err != nil {
		t.Fatal(err)
	}
}

func TestCutoverCreatesHealthRouteForUnusedTarget(t *testing.T) {
	o, provider := cutoverTestOrchestrator(t)
	o.Project.Services[1].Plan.ImageID = "img-test"
	o.Project.Services[1].Plan.InstanceType = "g5.xlarge"
	o.Project.Assets = types.ProjectAssets{Images: []plan.Image{{Component: plan.ComponentID("img-test"), Resolved: &plan.ImageResolution{}}}, StateImages: []state.Image{{Component: state.ComponentID("img-test"), Status: state.ImageStatusReady, Build: state.ImageBuild{Destination: state.ImageDestination{AMIID: "ami-test"}}}}}
	delete(o.Project.Services[1].State.DeployJournal.Resources, types.ResourceKeyServiceBootstrapListenerRule)
	delete(o.StateProject.Services[1].AWS.DeployJournal.Resources, types.ResourceKeyServiceBootstrapListenerRule)
	if err := o.reserveEndpointCutovers(); err != nil {
		t.Fatal(err)
	}
	if err := o.prepareEndpointAuthCutover(context.Background(), o.Project.Endpoints[0]); err != nil {
		t.Fatal(err)
	}
	if provider.serviceCalls != 1 || provider.waitService != "new" {
		t.Fatalf("health route calls=%d, acknowledgement service=%q", provider.serviceCalls, provider.waitService)
	}
	if !serviceHasBootstrapListenerRule(*findObservedRuntimeService(o.StateProject.Services, "new")) {
		t.Fatal("health route must be recorded for retry and cleanup")
	}
}

func TestReserveCutoverRejectsDeletingOldService(t *testing.T) {
	o, _ := cutoverTestOrchestrator(t)
	o.Project.Services[0].OnDeploy = common.ActionDelete
	if err := o.reserveEndpointCutovers(); err == nil {
		t.Fatal("old service deletion must not race cutover")
	}
}

func TestRepeatedCutoverRejectsOtherEndpointOnPreviousService(t *testing.T) {
	o, _ := cutoverTestOrchestrator(t)
	if err := o.reserveEndpointCutovers(); err != nil {
		t.Fatal(err)
	}
	o.Project.Endpoints = append(o.Project.Endpoints, types.Endpoint{ID: "other", Plan: types.EndpointConfig{ServiceID: "old"}})
	if err := o.reserveEndpointCutovers(); err == nil {
		t.Fatal("repeated cutover must still reject an old service with another endpoint")
	}
}

func TestReserveCutoverRejectsReuseOfPreviousService(t *testing.T) {
	o, _ := cutoverTestOrchestrator(t)
	if err := o.reserveEndpointCutovers(); err != nil {
		t.Fatal(err)
	}
	o.Project.Endpoints = append(o.Project.Endpoints, types.Endpoint{ID: "other", OnDeploy: common.ActionCreate, Plan: types.EndpointConfig{ServiceID: "old"}})
	if err := o.reserveEndpointCutovers(); err == nil {
		t.Fatal("reusing a prior service must be blocked while its policy is retained")
	}
}

func TestCutoverHistorySurvivesEndpointCompletion(t *testing.T) {
	o, _ := cutoverTestOrchestrator(t)
	if err := o.reserveEndpointCutovers(); err != nil {
		t.Fatal(err)
	}
	o.updateEndpointStateAfterDeploy(0, o.Project.Endpoints[0], &EndpointDeployment{TargetGroupARN: "new-tg"})
	got := o.StateProject.Endpoints[0].AWS.CutoverPreviousServices
	if len(got) != 1 || got[0] != "old" {
		t.Fatalf("cutover history lost at completion: %v", got)
	}
}

func TestCutoverDoesNotTouchRoutingUntilAcknowledged(t *testing.T) {
	o, provider := cutoverTestOrchestrator(t)
	if err := o.reserveEndpointCutovers(); err != nil {
		t.Fatal(err)
	}
	provider.waitErr = errors.New("not ready")
	if err := o.deployEndpoints(context.Background()); err == nil {
		t.Fatal("expected readiness failure")
	}
	if provider.routingCalls != 0 {
		t.Fatal("routing must not be touched before acknowledgement")
	}
	provider.waitErr = nil
	err := o.deployEndpoints(context.Background())
	if err == nil || !strings.Contains(err.Error(), "routing sentinel") {
		t.Fatalf("expected routing after acknowledgement: %v", err)
	}
	if provider.routingCalls != 1 {
		t.Fatalf("routing calls = %d", provider.routingCalls)
	}
	provider.waitErr = errors.New("not ready on retry")
	if err := o.deployEndpoints(context.Background()); err == nil || !strings.Contains(err.Error(), "not ready on retry") {
		t.Fatalf("failed routing retry must recheck readiness: %v", err)
	}
	if provider.routingCalls != 1 {
		t.Fatal("failed routing retry bypassed auth acknowledgement")
	}
	o.StateProject.Endpoints[0].Status = state.EndpointStatusUpdating
	err = o.deployEndpoints(context.Background())
	if err == nil || !strings.Contains(err.Error(), "not ready on retry") {
		t.Fatalf("interrupted routing retry must recheck readiness: %v", err)
	}
	if provider.routingCalls != 1 {
		t.Fatal("interrupted routing retry bypassed auth acknowledgement")
	}
}
