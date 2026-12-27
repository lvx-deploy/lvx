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
	"time"

	"lvx-deploy/internal/deploy/deployment"
	"lvx-deploy/internal/repository"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

func TestOrchestratorComponentStateDoesNotAliasInput(t *testing.T) {
	now := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	journal := func() *state.AWSDeployJournal {
		return &state.AWSDeployJournal{Resources: map[string]state.AWSDeployResource{"resource": {ID: "original"}}}
	}
	input := state.Project{ID: "prj-test1234", Meta: common.ProjectMeta{UpdatedAt: &now},
		Services: []state.Service{{Component: state.ComponentID("srv-only"), AWS: &state.ServiceAWS{
			DeployJournal: journal(), ReconciledAuthManifest: &state.ServiceReconciledAuthManifest{Revision: 1},
		}}},
		Endpoints: []state.Endpoint{{Component: state.ComponentID("ept-only"), AWS: &state.EndpointAWS{DeployJournal: journal()}}},
		Keys:      []state.Key{{Component: state.ComponentID("key-only"), AWS: &state.KeyAWS{DeployJournal: journal()}}},
	}
	o, err := NewOrchestrator(&plan.Project{ID: input.ID}, &input)
	if err != nil {
		t.Fatal(err)
	}
	if len(o.Project.Services) != 0 || len(o.Project.Endpoints) != 0 || len(o.Project.Keys) != 0 {
		t.Fatal("state-only components were added to the plan")
	}
	o.StateProject.Services[0].AWS.DeployJournal.Resources["resource"] = state.AWSDeployResource{ID: "changed"}
	o.StateProject.Services[0].AWS.ReconciledAuthManifest.Revision = 2
	o.StateProject.Endpoints[0].AWS.DeployJournal.Resources["resource"] = state.AWSDeployResource{ID: "changed"}
	o.StateProject.Keys[0].AWS.DeployJournal.Resources["resource"] = state.AWSDeployResource{ID: "changed"}
	wantTime := now
	*o.StateProject.Meta.UpdatedAt = now.Add(time.Hour)
	if input.Services[0].AWS.DeployJournal.Resources["resource"].ID != "original" || input.Services[0].AWS.ReconciledAuthManifest.Revision != 1 || input.Endpoints[0].AWS.DeployJournal.Resources["resource"].ID != "original" || input.Keys[0].AWS.DeployJournal.Resources["resource"].ID != "original" {
		t.Fatal("observed component state aliases the caller's input")
	}
	if !input.Meta.UpdatedAt.Equal(wantTime) {
		t.Fatal("observed project metadata aliases the caller's input")
	}
}

func TestEndpointAndKeyProviderSnapshotsDoNotMutateObservedState(t *testing.T) {
	endpoint := types.Endpoint{ID: "ept-test", State: state.Endpoint{AWS: &state.EndpointAWS{
		ListenerRuleARN: "arn:current", DeployJournal: &state.AWSDeployJournal{Resources: map[string]state.AWSDeployResource{"rule": {ARN: "arn:current"}}},
	}}}
	key := types.Key{ID: "key-test", State: state.Key{AWS: &state.KeyAWS{
		SecretARN: "arn:secret", DeployJournal: &state.AWSDeployJournal{Resources: map[string]state.AWSDeployResource{"secret": {ARN: "arn:secret"}}},
	}}}
	o := &Orchestrator{StateProject: testObserved(&types.Project{Endpoints: []types.Endpoint{endpoint}, Keys: []types.Key{key}})}
	attachTestWorkspace(o, nil)
	endpointSnapshot := o.endpointFromObservedState(endpoint)
	keySnapshot := o.keyFromObservedState(key)
	endpointSnapshot.State.AWS.ListenerRuleARN = "arn:changed"
	endpointSnapshot.State.AWS.DeployJournal.Resources["rule"] = state.AWSDeployResource{ARN: "arn:changed"}
	keySnapshot.State.AWS.SecretARN = "arn:changed"
	keySnapshot.State.AWS.DeployJournal.Resources["secret"] = state.AWSDeployResource{ARN: "arn:changed"}
	if endpoint.State.AWS.ListenerRuleARN != "arn:current" || endpoint.State.AWS.DeployJournal.Resources["rule"].ARN != "arn:current" || key.State.AWS.SecretARN != "arn:secret" || key.State.AWS.DeployJournal.Resources["secret"].ARN != "arn:secret" {
		t.Fatal("provider snapshot mutated observed endpoint or key state")
	}
}

func TestServiceProviderSnapshotDoesNotMutateObservedState(t *testing.T) {
	service := types.Service{ID: "srv-test", Plan: types.ServiceConfig{GPU: &plan.ImageGPU{Model: "original"}}, State: types.ServiceState{
		DeployJournal:          &state.AWSDeployJournal{Resources: map[string]state.AWSDeployResource{"asg": {Name: "original"}}},
		ReconciledAuthManifest: &state.ServiceReconciledAuthManifest{Revision: 1},
	}}
	snapshot := serviceProviderSnapshot(service)
	snapshot.Plan.GPU.Model = "changed"
	snapshot.State.DeployJournal.Resources["asg"] = state.AWSDeployResource{Name: "changed"}
	snapshot.State.ReconciledAuthManifest.Revision = 2
	if service.Plan.GPU.Model != "original" || service.State.DeployJournal.Resources["asg"].Name != "original" || service.State.ReconciledAuthManifest.Revision != 1 {
		t.Fatal("provider snapshot mutated the original service")
	}
}

func TestServiceViewRefreshIsIsolatedAfterJournalUpdates(t *testing.T) {
	t.Chdir(t.TempDir())
	repo := repository.New()
	writeKeyAuthReconcileFixture(t, repo, "")
	o := readKeyAuthReconcileOrchestrator(t, repo, stubCloudProvider{})
	if len(o.Project.Services) != 1 || len(o.StateProject.Services) != 1 {
		t.Fatal("fixture missing service")
	}
	observed := &o.StateProject.Services[0]
	if observed.AWS.ReconciledAuthManifest == nil || o.Project.Services[0].State.ReconciledAuthManifest == nil {
		t.Fatal("fixture missing reconciled authentication")
	}
	originalRevision := observed.AWS.ReconciledAuthManifest.Revision
	o.Project.Services[0].State.ReconciledAuthManifest.Revision++
	if observed.AWS.ReconciledAuthManifest.Revision != originalRevision {
		t.Fatal("merged service view aliases observed authentication state")
	}
	observed.AWS.DeployJournal = &state.AWSDeployJournal{Resources: map[string]state.AWSDeployResource{
		types.ResourceKeyServiceASG: {Name: "asg-current"},
	}}
	service := o.Project.Services[0]
	o.markServiceJournalRunning(service, state.OperationCreate, types.StepAWSServiceDeployStart)
	if err := o.updateServiceJournalFromStepEvent(service.ID, state.OperationCreate, deployment.StepEvent{StepKey: types.StepAWSServiceIAMCreate, Status: state.StatusRunning}); err != nil {
		t.Fatal(err)
	}
	viewJournal := o.Project.Services[0].State.DeployJournal
	if viewJournal == nil || viewJournal.CurrentStep != types.StepAWSServiceIAMCreate {
		t.Fatalf("merged service journal did not refresh: %+v", viewJournal)
	}
	viewJournal.Resources[types.ResourceKeyServiceASG] = state.AWSDeployResource{Name: "asg-mutated"}
	if o.StateProject.Services[0].AWS.DeployJournal.Resources[types.ResourceKeyServiceASG].Name != "asg-current" {
		t.Fatal("refreshed merged service journal aliases observed state")
	}
}

func TestEndpointViewRefreshIsIsolatedAfterJournalUpdates(t *testing.T) {
	t.Chdir(t.TempDir())
	repo := repository.New()
	writeKeyAuthReconcileFixture(t, repo, "")
	o := readKeyAuthReconcileOrchestrator(t, repo, stubCloudProvider{})
	if len(o.Project.Endpoints) != 1 || len(o.StateProject.Endpoints) != 1 || o.Project.Endpoints[0].State.AWS == nil {
		t.Fatal("fixture missing deployed endpoint")
	}
	observed := &o.StateProject.Endpoints[0]
	original := observed.AWS.ListenerRuleARN
	o.Project.Endpoints[0].State.AWS.ListenerRuleARN = "arn:view"
	if observed.AWS.ListenerRuleARN != original {
		t.Fatal("merged endpoint view aliases observed state")
	}
	observed.AWS.DeployJournal = &state.AWSDeployJournal{Resources: map[string]state.AWSDeployResource{
		types.ResourceKeyEndpointListenerRule: {ARN: "arn:current"},
	}}
	endpoint := o.Project.Endpoints[0]
	o.markEndpointJournalRunning(endpoint, state.OperationCreate, types.StepAWSEndpointDeployStart)
	if err := o.updateEndpointJournalFromStepEvent(endpoint.ID, state.OperationCreate, deployment.StepEvent{StepKey: types.StepAWSEndpointDNSVerify, Status: state.StatusRunning}); err != nil {
		t.Fatal(err)
	}
	viewJournal := o.Project.Endpoints[0].State.AWS.DeployJournal
	if viewJournal == nil || viewJournal.CurrentStep != types.StepAWSEndpointDNSVerify {
		t.Fatalf("merged endpoint journal did not refresh: %+v", viewJournal)
	}
	viewJournal.Resources[types.ResourceKeyEndpointListenerRule] = state.AWSDeployResource{ARN: "arn:view"}
	if o.StateProject.Endpoints[0].AWS.DeployJournal.Resources[types.ResourceKeyEndpointListenerRule].ARN != "arn:current" {
		t.Fatal("refreshed endpoint journal aliases observed state")
	}
}

func TestKeyViewRefreshIsIsolatedAfterJournalUpdates(t *testing.T) {
	t.Chdir(t.TempDir())
	repo := repository.New()
	writeKeyAuthReconcileFixture(t, repo, common.ActionRotate)
	o := readKeyAuthReconcileOrchestrator(t, repo, stubCloudProvider{})
	if len(o.Project.Keys) != 1 || len(o.StateProject.Keys) != 1 || o.Project.Keys[0].State.AWS == nil {
		t.Fatal("fixture missing deployed key")
	}
	original := o.StateProject.Keys[0].AWS.SecretARN
	o.Project.Keys[0].State.AWS.SecretARN = "arn:view"
	if o.StateProject.Keys[0].AWS.SecretARN != original {
		t.Fatal("merged key view aliases observed state")
	}
	o.StateProject.Keys[0].AWS.DeployJournal = &state.AWSDeployJournal{Resources: map[string]state.AWSDeployResource{
		types.ResourceKeyKeySecret: {ARN: "arn:current"},
	}}
	key := o.Project.Keys[0]
	o.markKeyJournalRunning(key, state.OperationRotate, types.StepAWSKeyDeployStart)
	if err := o.updateKeyJournalFromStepEvent(key.ID, state.OperationRotate, deployment.StepEvent{StepKey: types.StepAWSKeySecretRotate, Status: state.StatusRunning}); err != nil {
		t.Fatal(err)
	}
	viewJournal := o.Project.Keys[0].State.AWS.DeployJournal
	if viewJournal == nil || viewJournal.CurrentStep != types.StepAWSKeySecretRotate {
		t.Fatalf("merged key journal did not refresh: %+v", viewJournal)
	}
	viewJournal.Resources[types.ResourceKeyKeySecret] = state.AWSDeployResource{ARN: "arn:view"}
	if o.StateProject.Keys[0].AWS.DeployJournal.Resources[types.ResourceKeyKeySecret].ARN != "arn:current" {
		t.Fatal("refreshed key journal aliases observed state")
	}
}
