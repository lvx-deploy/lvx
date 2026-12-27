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
	"lvx-deploy/internal/deploy/render"
	"reflect"
	"testing"

	"lvx-deploy/internal/deploy/deployment"
	"lvx-deploy/internal/deploy/pipeline"
	"lvx-deploy/internal/planner"
	"lvx-deploy/internal/repository"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

type failingFoundationProvider struct{ err error }

func (failingFoundationProvider) Name() string { return "network" }
func (p failingFoundationProvider) NetworkDeployer(types.Network) NetworkDeployer {
	return failingFoundationDeployer{err: p.err}
}

type failingFoundationDeployer struct {
	NetworkDeployer
	err error
}

func (d failingFoundationDeployer) DeployFoundation(context.Context) (*NetworkDeployment, error) {
	return nil, d.err
}
func (failingFoundationDeployer) SnapshotDeployment() *NetworkDeployment {
	return &NetworkDeployment{Provider: "aws", Resources: map[string]string{"vpc_id": "vpc-partial"}}
}

type failingSecondStateWrite struct {
	repository.Repository
	err      error
	writes   int
	observed state.Project
}

func (r *failingSecondStateWrite) WriteState(observed state.Project) error {
	r.writes++
	if r.writes == 2 {
		r.observed = observed
		return r.err
	}
	return r.Repository.WriteState(observed)
}

func TestFoundationFailurePreservesSnapshotAndCheckpointError(t *testing.T) {
	t.Chdir(t.TempDir())
	operationErr := errors.New("foundation provider failure")
	checkpointErr := errors.New("state write failure")
	repo := &failingSecondStateWrite{Repository: repository.New(), err: checkpointErr}
	desired := plan.Project{ID: "prj-test1234", Network: plan.DefaultNetwork("", 0)}
	observed := state.Project{ID: desired.ID}
	o, err := NewOrchestrator(&desired, &observed, WithRepository(repo))
	if err != nil {
		t.Fatal(err)
	}
	o.SetRenderer(render.NewRendererWithWriter(io.Discard))
	o.RegisterProvider(common.ProviderAWS, failingFoundationProvider{err: operationErr})
	err = o.deployNetworkFoundation(context.Background())
	if !errors.Is(err, operationErr) || !errors.Is(err, checkpointErr) {
		t.Fatalf("expected provider and checkpoint errors, got %v", err)
	}
	if repo.observed.Network.AWS == nil || repo.observed.Network.AWS.DeployJournal == nil || repo.observed.Network.AWS.DeployJournal.Resources[types.ResourceKeyVPC].ID != "vpc-partial" {
		t.Fatalf("failed checkpoint did not include partial VPC state: %+v", repo.observed.Network)
	}
}

func TestFoundationPreparationUsesObservedNetwork(t *testing.T) {
	stale := &types.Network{State: types.NetworkState{AWS: &types.NetworkStateAWS{
		Foundation: types.NetworkStateAWSFoundation{VPC: types.NetworkStateAWSVPC{ID: "vpc-stale"}},
	}}}
	current := &types.Network{State: types.NetworkState{AWS: &types.NetworkStateAWS{
		Foundation: types.NetworkStateAWSFoundation{VPC: types.NetworkStateAWSVPC{ID: "vpc-current"}},
	}}}
	o := &Orchestrator{Project: &types.Project{Network: stale}, StateProject: testObserved(&types.Project{Network: current})}
	attachTestWorkspace(o, nil)
	// No provider is registered; the function stops after local preparation.
	if err := o.deployNetworkFoundation(context.Background()); err == nil {
		t.Fatal("expected missing provider error")
	}
	if got := o.StateProject.Network.AWS.Foundation.VPC.ID; got != "vpc-current" {
		t.Fatalf("foundation preparation overwrote current VPC with %q", got)
	}
}

func TestNetworkProviderSnapshotDoesNotMutateObservedState(t *testing.T) {
	network := types.Network{State: types.NetworkState{AWS: &types.NetworkStateAWS{
		Foundation: types.NetworkStateAWSFoundation{Subnets: []types.NetworkStateAWSSubnet{{ID: "subnet-original"}}},
		Edge:       &types.NetworkStateAWSEdge{Listeners: []types.NetworkStateAWSListener{{ARN: "arn:original"}}},
		DeployJournal: &state.AWSDeployJournal{Resources: map[string]state.AWSDeployResource{
			types.ResourceKeyVPC: {ID: "vpc-original"},
		}},
	}}}
	snapshot := networkProviderSnapshot(network)
	snapshot.State.AWS.Foundation.Subnets[0].ID = "subnet-changed"
	snapshot.State.AWS.Edge.Listeners[0].ARN = "arn:changed"
	snapshot.State.AWS.DeployJournal.Resources[types.ResourceKeyVPC] = state.AWSDeployResource{ID: "vpc-changed"}
	if network.State.AWS.Foundation.Subnets[0].ID != "subnet-original" || network.State.AWS.Edge.Listeners[0].ARN != "arn:original" || network.State.AWS.DeployJournal.Resources[types.ResourceKeyVPC].ID != "vpc-original" {
		t.Fatal("network provider snapshot mutated observed state")
	}
}

func TestOrchestratorNetworkBackfillDoesNotMutateInput(t *testing.T) {
	desired := plan.Project{ID: "prj-test1234", Network: plan.DefaultNetwork("", 0)}
	input := state.Project{ID: desired.ID, Network: state.Network{
		Status: state.NetworkStatusReady,
		AWS: &state.NetworkAWS{
			Edge: state.NetworkAWSEdge{SecurityGroups: &state.NetworkSecurityGroups{}},
			DeployJournal: &state.AWSDeployJournal{Resources: map[string]state.AWSDeployResource{
				types.ResourceKeyVPC:         {ID: "vpc-current"},
				types.ResourceKeySecGroupALB: {ID: "sg-current"},
			}},
		},
	}}
	o, err := NewOrchestrator(&desired, &input)
	if err != nil {
		t.Fatal(err)
	}
	if input.Network.AWS.Foundation.VPC.ID != "" || input.Network.AWS.Edge.SecurityGroups.LoadBalancerSGID != "" {
		t.Fatal("network backfill mutated the caller's input")
	}
	got := o.StateProject.Network.AWS
	if got.Foundation.VPC.ID != "vpc-current" || got.Edge.SecurityGroups.LoadBalancerSGID != "sg-current" {
		t.Fatalf("backfilled resources missing from observed state: %+v", got)
	}
	got.DeployJournal.Resources[types.ResourceKeyVPC] = state.AWSDeployResource{ID: "vpc-mutated"}
	if input.Network.AWS.DeployJournal.Resources[types.ResourceKeyVPC].ID != "vpc-current" {
		t.Fatal("observed network journal aliases the caller's input")
	}
}

func TestNetworkViewRefreshIsIsolatedAfterJournalUpdates(t *testing.T) {
	desired := plan.Project{ID: "prj-test1234", Network: plan.DefaultNetwork("", 0)}
	input := state.Project{ID: desired.ID, Network: state.Network{Status: state.NetworkStatusReady, AWS: &state.NetworkAWS{
		Foundation: state.NetworkAWSFoundation{VPC: state.NetworkVPC{ID: "vpc-current"}},
		DeployJournal: &state.AWSDeployJournal{Resources: map[string]state.AWSDeployResource{
			types.ResourceKeyVPC: {ID: "vpc-current"},
		}},
	}}}
	o, err := NewOrchestrator(&desired, &input)
	if err != nil {
		t.Fatal(err)
	}
	o.Project.Network.State.AWS.Foundation.VPC.ID = "vpc-view"
	if o.StateProject.Network.AWS.Foundation.VPC.ID != "vpc-current" {
		t.Fatal("merged network view aliases observed state")
	}
	o.markNetworkJournalRunning(o.Project.Network, state.OperationCreate, types.StepAWSDeployStart)
	if err := o.updateNetworkJournalFromStepEvent("", state.OperationCreate, deployment.StepEvent{StepKey: types.StepAWSCreateVPC, Status: state.StatusRunning}); err != nil {
		t.Fatal(err)
	}
	viewJournal := o.Project.Network.State.AWSDeployJournal()
	observedJournal := o.StateProject.Network.AWS.DeployJournal
	if viewJournal == nil || observedJournal == nil || viewJournal.CurrentStep != types.StepAWSCreateVPC {
		t.Fatalf("merged journal did not refresh: %+v", viewJournal)
	}
	viewJournal.Resources[types.ResourceKeyVPC] = state.AWSDeployResource{ID: "vpc-view"}
	if observedJournal.Resources[types.ResourceKeyVPC].ID != "vpc-current" {
		t.Fatal("refreshed merged journal aliases observed state")
	}
}

func TestNetworkDeploymentFromStateRetainsProjectAndEdgeResources(t *testing.T) {
	for _, journal := range []*state.AWSDeployJournal{
		nil,
		{Resources: map[string]state.AWSDeployResource{types.ResourceKeyVPC: {ID: "vpc-1"}}},
	} {
		network := &types.Network{State: types.NetworkState{AWS: &types.NetworkStateAWS{
			Foundation: types.NetworkStateAWSFoundation{VPC: types.NetworkStateAWSVPC{ID: "vpc-1"},
				Subnets: []types.NetworkStateAWSSubnet{{ID: "subnet-1", Public: true}}},
			Edge: &types.NetworkStateAWSEdge{SecurityGroups: types.NetworkStateAWSSecurityGroups{LoadBalancerSGID: "sg-alb", BaseSGID: "sg-base"},
				LoadBalancer: &types.NetworkStateAWSLoadBalancer{ARN: "arn:alb"},
				Listeners:    []types.NetworkStateAWSListener{{ARN: "arn:https", Port: 443, Protocol: "HTTPS"}}},
			DeployJournal: journal,
		}}}
		o := &Orchestrator{StateProject: testObserved(&types.Project{StateProvider: state.ProjectProvider{AWS: &state.ProviderAWS{
			Region: "us-west-2", AccountID: "123456789012", Storage: state.Storage{BucketName: "staging-bucket"},
		}}, Network: network})}
		attachTestWorkspace(o, nil)
		got := o.networkDeploymentFromState(network)
		if got.Region != "us-west-2" || got.AccountID != "123456789012" || got.Resources["staging_bucket_name"] != "staging-bucket" || got.Resources["vpc_id"] != "vpc-1" || got.Resources["alb_sg_id"] != "sg-alb" || got.Resources["base_sg_id"] != "sg-base" || got.Resources["load_balancer_arn"] != "arn:alb" || got.ListenerHTTPSARN != "arn:https" || len(got.PublicSubnetIDs) != 1 || got.PublicSubnetIDs[0] != "subnet-1" {
			t.Fatalf("incomplete network snapshot (journal=%v): %+v", journal != nil, got)
		}
		got.Resources["vpc_id"] = "vpc-mutated"
		got.PublicSubnetIDs[0] = "subnet-mutated"
		current := o.networkDeploymentForService(types.Service{})
		if current.Resources["vpc_id"] != "vpc-1" || current.PublicSubnetIDs[0] != "subnet-1" {
			t.Fatal("mutating a provider projection changed observed network state")
		}
	}
}

func TestNetworkProjectionSurvivesCheckpointReload(t *testing.T) {
	t.Chdir(t.TempDir())
	repo := repository.New()
	desired := plan.Project{ID: "prj-test1234", Network: plan.DefaultNetwork("", 0)}
	observed := state.Project{ID: desired.ID, Provider: state.ProjectProvider{AWS: &state.ProviderAWS{
		Region: "us-west-2", AccountID: "123456789012", Storage: state.Storage{BucketName: "staging-bucket"},
	}}}
	o, err := NewOrchestrator(&desired, &observed, WithRepository(repo))
	if err != nil {
		t.Fatal(err)
	}
	deployment := &NetworkDeployment{
		Provider: "aws", Region: "us-west-2", VPCCIDR: "10.0.0.0/16",
		Resources:         map[string]string{"vpc_id": "vpc-1", "alb_sg_id": "sg-alb", "base_sg_id": "sg-base", "load_balancer_arn": "arn:alb"},
		AvailabilityZones: []string{"us-west-2a"}, PublicSubnetIDs: []string{"subnet-public"},
		PublicSubnetCIDRs: []string{"10.0.0.0/20"}, ListenerARN: "arn:http", ListenerHTTPSARN: "arn:https",
	}
	o.updateNetworkStateAfterDeploy(o.Project.Network, deployment)
	before := o.networkDeploymentForService(types.Service{})
	if err := o.WriteObservedState(); err != nil {
		t.Fatal(err)
	}
	reloaded, err := repo.ReadState()
	if err != nil {
		t.Fatal(err)
	}
	fresh, err := NewOrchestrator(&desired, &reloaded, WithRepository(repo))
	if err != nil {
		t.Fatal(err)
	}
	after := fresh.networkDeploymentForService(types.Service{})
	if before.Resources["vpc_id"] != "vpc-1" || before.Resources["alb_sg_id"] != "sg-alb" || before.Resources["load_balancer_arn"] != "arn:alb" || before.ListenerHTTPSARN != "arn:https" {
		t.Fatalf("projection omitted deployed resources: %+v", before)
	}
	if !reflect.DeepEqual(before.Resources, after.Resources) || !reflect.DeepEqual(before.PublicSubnetIDs, after.PublicSubnetIDs) || before.ListenerARN != after.ListenerARN || before.ListenerHTTPSARN != after.ListenerHTTPSARN || before.Region != after.Region || before.AccountID != after.AccountID {
		t.Fatalf("provider projection changed after reload: before=%+v after=%+v", before, after)
	}
}

func TestEndpointNetworkResultDoesNotAliasObservedState(t *testing.T) {
	work := &types.Network{State: types.NetworkState{Status: types.NetworkStatusReady, AWS: &types.NetworkStateAWS{
		DeployJournal: &state.AWSDeployJournal{Resources: map[string]state.AWSDeployResource{types.ResourceKeyVPC: {ID: "vpc-original"}}},
		Edge:          &types.NetworkStateAWSEdge{Listeners: []types.NetworkStateAWSListener{{ARN: "arn:original"}}},
	}}}
	o := &Orchestrator{StateProject: &state.Project{}}
	attachTestWorkspace(o, nil)
	o.applyEndpointNetwork(work)
	work.State.AWS.DeployJournal.Resources[types.ResourceKeyVPC] = state.AWSDeployResource{ID: "vpc-mutated"}
	work.State.AWS.Edge.Listeners[0].ARN = "arn:mutated"
	if o.StateProject.Network.AWS.DeployJournal.Resources[types.ResourceKeyVPC].ID != "vpc-original" || o.StateProject.Network.AWS.Edge.Listeners[0].ARN != "arn:original" {
		t.Fatal("provider working snapshot aliases observed network state")
	}
}

func TestRefreshMergedProjectDoesNotMutateObservedNetwork(t *testing.T) {
	desired := plan.Project{ID: "prj-test1234", Network: plan.DefaultNetwork("", 0)}
	input := state.Project{ID: desired.ID, Network: state.Network{Status: state.NetworkStatusReady, AWS: &state.NetworkAWS{DeployJournal: &state.AWSDeployJournal{Resources: map[string]state.AWSDeployResource{types.ResourceKeyVPC: {ID: "vpc-current"}}}}}}
	o, err := NewOrchestrator(&desired, &input)
	if err != nil {
		t.Fatal(err)
	}
	o.StateProject.Network.AWS.Foundation.VPC.ID = ""
	if err := o.RefreshMergedProject(desired); err != nil {
		t.Fatal(err)
	}
	if o.StateProject.Network.AWS.Foundation.VPC.ID != "" {
		t.Fatal("refresh backfilled the authoritative state through a shared pointer")
	}
	if o.Project.Network.State.AWS.Foundation.VPC.ID != "vpc-current" {
		t.Fatal("merged view did not derive journal resources")
	}
}

func TestDeployPlanExecutesStandaloneFoundationUpdate(t *testing.T) {
	t.Chdir(t.TempDir())
	desired := plan.Project{ID: "prj-test1234", Network: plan.DefaultNetwork("", 0)}
	desired.Network.Foundation.OnDeploy = common.ActionUpdate
	observed := state.Project{ID: desired.ID, Network: state.Network{Status: state.NetworkStatusFoundationReady, AWS: &state.NetworkAWS{}}}
	o, err := NewOrchestrator(&desired, &observed, WithRepository(repository.New()))
	if err != nil {
		t.Fatal(err)
	}
	o.SetRenderer(render.NewRendererWithWriter(io.Discard))
	cause := errors.New("foundation update reached provider")
	o.RegisterProvider(common.ProviderAWS, failingFoundationProvider{err: cause})
	o.ExecutionPlan = &planner.ExecutionPlan{Diff: &planner.DiffResult{Network: planner.NetworkDiff{ToUpdate: o.Project.Network}}, Operations: []planner.Operation{{Phase: pipeline.Foundation, ComponentType: common.ComponentKindNetwork, ComponentID: planner.NetworkFoundationComponentID, Action: common.ActionUpdate}}}
	if err := o.DeployPlan(context.Background()); !errors.Is(err, cause) {
		t.Fatalf("deploy error = %v", err)
	}
}

type successfulFoundationUpdateProvider struct{ calls int }

func (*successfulFoundationUpdateProvider) Name() string { return "network" }
func (p *successfulFoundationUpdateProvider) NetworkDeployer(types.Network) NetworkDeployer {
	return &successfulFoundationUpdateDeployer{provider: p}
}

type successfulFoundationUpdateDeployer struct {
	NetworkDeployer
	provider *successfulFoundationUpdateProvider
}

func (d *successfulFoundationUpdateDeployer) DeployFoundation(context.Context) (*NetworkDeployment, error) {
	d.provider.calls++
	return &NetworkDeployment{Provider: "aws", CreatedAt: "2026-01-01T00:00:00Z", UpdatedAt: "2026-01-01T00:00:01Z", Resources: map[string]string{"vpc_id": "vpc-existing"}}, nil
}

func TestFoundationUpdatePersistsClearedIntent(t *testing.T) {
	t.Chdir(t.TempDir())
	repo := repository.New()
	desired := plan.Project{ID: "prj-test1234", Network: plan.DefaultNetwork("", 0)}
	desired.Network.Foundation.OnDeploy = common.ActionUpdate
	if err := repo.WritePlan(desired); err != nil {
		t.Fatal(err)
	}
	observed := state.Project{ID: desired.ID, Network: state.Network{Status: state.NetworkStatusFoundationReady, AWS: &state.NetworkAWS{Foundation: state.NetworkAWSFoundation{VPC: state.NetworkVPC{ID: "vpc-existing"}}}}}
	o, err := NewOrchestrator(&desired, &observed, WithRepository(repo))
	if err != nil {
		t.Fatal(err)
	}
	o.SetRenderer(render.NewRendererWithWriter(io.Discard))
	provider := &successfulFoundationUpdateProvider{}
	o.RegisterProvider(common.ProviderAWS, provider)
	o.ExecutionPlan = &planner.ExecutionPlan{Diff: &planner.DiffResult{Network: planner.NetworkDiff{ToUpdate: o.Project.Network}}, Operations: []planner.Operation{{Phase: pipeline.Foundation, ComponentType: common.ComponentKindNetwork, ComponentID: planner.NetworkFoundationComponentID, Action: common.ActionUpdate}}}
	if err := o.DeployPlan(context.Background()); err != nil {
		t.Fatal(err)
	}
	persisted, err := repo.ReadPlan()
	if err != nil {
		t.Fatal(err)
	}
	if provider.calls != 1 || persisted.Network.Foundation.OnDeploy != "" {
		t.Fatalf("update calls=%d, persisted intent=%q", provider.calls, persisted.Network.Foundation.OnDeploy)
	}
}
