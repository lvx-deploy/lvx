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
	"testing"

	"lvx-deploy/internal/deploy/deployment"
	"lvx-deploy/internal/repository"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

type recordingEndpointProvider struct {
	stubCloudProvider
	got types.Endpoint
	err error
}

func (p *recordingEndpointProvider) EndpointDeployer(endpoint types.Endpoint, _ types.Service) EndpointDeployer {
	p.got = endpoint
	return recordingEndpointDeployer{err: p.err}
}

type recordingEndpointDeployer struct{ err error }

func (d recordingEndpointDeployer) Deploy(context.Context, *NetworkDeployment) (*EndpointDeployment, error) {
	return nil, d.err
}
func (d recordingEndpointDeployer) Delete(context.Context, *EndpointDeployment) error { return d.err }

func TestEndpointProviderReceivesObservedHandles(t *testing.T) {
	for _, operation := range []string{"deploy", "bootstrap-routing", "delete"} {
		t.Run(operation, func(t *testing.T) {
			t.Chdir(t.TempDir())
			cause := errors.New("provider failure")
			provider := &recordingEndpointProvider{err: cause}
			endpoint := types.Endpoint{ID: "ept-test", Plan: types.EndpointConfig{Name: "api", ServiceID: "srv-test"},
				State: state.Endpoint{Component: state.ComponentID("ept-test"), AWS: &state.EndpointAWS{ListenerRuleARN: "arn:stale"}}}
			observed := endpoint
			observed.State.AWS = &state.EndpointAWS{ListenerRuleARN: "arn:current", CertificateARN: "arn:certificate"}
			stateProject := testObserved(&types.Project{ID: "prj-test1234", Endpoints: []types.Endpoint{observed}})
			o := &Orchestrator{
				Project:      &types.Project{ID: "prj-test1234", Endpoints: []types.Endpoint{endpoint}, Services: []types.Service{{ID: "srv-test"}}},
				StateProject: stateProject,
				Providers:    map[common.Provider]CloudProvider{common.ProviderAWS: provider},
				journal:      NewJournalWriter(stateProject), renderer: render.NewRendererWithWriter(io.Discard),
			}
			attachTestWorkspace(o, repository.New())
			var err error
			switch operation {
			case "deploy":
				err = o.deployOneEndpoint(context.Background(), 0, endpoint)
			case "bootstrap-routing":
				err = o.deployEndpointWithMode(context.Background(), endpoint, EndpointDeployModeBootstrapRouting)
			case "delete":
				err = o.deleteOneEndpoint(context.Background(), endpoint)
			}
			if !errors.Is(err, cause) {
				t.Fatalf("operation error = %v", err)
			}
			if provider.got.State.AWS == nil || provider.got.State.AWS.ListenerRuleARN != "arn:current" || provider.got.State.AWS.CertificateARN != "arn:certificate" {
				t.Fatalf("provider received stale endpoint state: %+v", provider.got.State.AWS)
			}
		})
	}
}

type endpointNetworkCheckpointProvider struct {
	stubCloudProvider
	repo  repository.Repository
	cause error
}

func (p *endpointNetworkCheckpointProvider) EndpointDeployer(_ types.Endpoint, _ types.Service) EndpointDeployer {
	return &endpointNetworkCheckpointDeployer{repo: p.repo, cause: p.cause}
}

type endpointNetworkCheckpointDeployer struct {
	network  *types.Network
	observer EndpointDeployStepObserver
	repo     repository.Repository
	cause    error
}

func (d *endpointNetworkCheckpointDeployer) BindNetwork(network *types.Network) { d.network = network }
func (d *endpointNetworkCheckpointDeployer) SetDeployStepObserver(observer EndpointDeployStepObserver) {
	d.observer = observer
}
func (d *endpointNetworkCheckpointDeployer) Deploy(context.Context, *NetworkDeployment) (*EndpointDeployment, error) {
	return nil, d.cause
}
func (d *endpointNetworkCheckpointDeployer) Delete(_ context.Context, _ *EndpointDeployment) error {
	d.network.State.AWS.Edge.Certificates = append(d.network.State.AWS.Edge.Certificates, types.NetworkStateAWSCertificate{Hostname: "api.example.com", ARN: "arn:cert"})
	if err := d.observer(deployment.StepEvent{StepKey: types.StepAWSEndpointCertificateRelease, Status: state.StatusRunning}); err != nil {
		return err
	}
	persisted, err := d.repo.ReadState()
	if err != nil {
		return err
	}
	if len(persisted.Network.AWS.Edge.Certificates) != 1 || persisted.Network.AWS.Edge.Certificates[0].ARN != "arn:cert" {
		return errors.New("network result missing from step checkpoint")
	}
	return d.cause
}

func TestEndpointDeleteCheckpointsNetworkWorkingStateBeforeFailure(t *testing.T) {
	t.Chdir(t.TempDir())
	repo := repository.New()
	desired := plan.Project{ID: "prj-test1234", Endpoints: []plan.Endpoint{{Component: plan.Component{ID: "ept-test", Name: "api", OnDeploy: common.ActionDelete}}}}
	observed := state.Project{ID: desired.ID, Network: state.Network{Status: state.NetworkStatusReady, AWS: &state.NetworkAWS{Edge: state.NetworkAWSEdge{LoadBalancer: &state.NetworkLoadBalancer{ARN: "arn:alb"}}}}, Endpoints: []state.Endpoint{{Component: state.ComponentID("ept-test"), AWS: &state.EndpointAWS{ListenerRuleARN: "arn:rule"}}}}
	o, err := NewOrchestrator(&desired, &observed, WithRepository(repo))
	if err != nil {
		t.Fatal(err)
	}
	cause := errors.New("delete interrupted")
	o.RegisterProvider(common.ProviderAWS, &endpointNetworkCheckpointProvider{repo: repo, cause: cause})
	if err := o.deleteOneEndpoint(context.Background(), o.Project.Endpoints[0]); !errors.Is(err, cause) {
		t.Fatalf("delete error = %v", err)
	}
	persisted, err := repo.ReadState()
	if err != nil {
		t.Fatal(err)
	}
	if len(persisted.Network.AWS.Edge.Certificates) != 1 || persisted.Network.AWS.Edge.Certificates[0].ARN != "arn:cert" {
		t.Fatalf("network result lost after failure: %+v", persisted.Network)
	}
}
