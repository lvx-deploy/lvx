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
	"testing"

	"lvx-deploy/internal/repository"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

type failingObservedStateRepository struct {
	repository.Repository
	err      error
	observed state.Project
}

func (r *failingObservedStateRepository) WriteState(observed state.Project) error {
	r.observed = observed
	return r.err
}

func TestBootstrapRoutingFailureReportsCheckpointFailure(t *testing.T) {
	t.Chdir(t.TempDir())
	operationErr := errors.New("provider failure")
	checkpointErr := errors.New("state write failure")
	repo := &failingObservedStateRepository{Repository: repository.New(), err: checkpointErr}
	service := types.Service{ID: "srv-test", Plan: types.ServiceConfig{Name: "service", ImageID: "img-test", InstanceType: "g5.xlarge"}}
	provider := &consoleServiceProvider{
		err: operationErr,
		result: &ServiceDeployment{Resources: map[string]string{
			types.ResourceKeyServiceSG: "sg-partial",
		}},
	}
	o := &Orchestrator{
		Project: &types.Project{ID: "prj-test1234", Services: []types.Service{service}, Assets: types.ProjectAssets{
			Images: []plan.Image{{Component: plan.ComponentID("img-test"), Resolved: &plan.ImageResolution{}}},
			StateImages: []state.Image{{Component: state.ComponentID("img-test"), Status: state.ImageStatusReady,
				Build: state.ImageBuild{Destination: state.ImageDestination{AMIID: "ami-test"}}}},
		}},
		StateProject: testObserved(&types.Project{ID: "prj-test1234"}),
		Providers:    map[common.Provider]CloudProvider{common.ProviderAWS: provider},
	}
	attachTestWorkspace(o, repo)
	err := o.deployServiceBootstrapRouting(context.Background(), service)
	if !errors.Is(err, operationErr) || !errors.Is(err, checkpointErr) {
		t.Fatalf("expected provider and checkpoint errors, got %v", err)
	}
	if len(repo.observed.Services) != 1 || repo.observed.Services[0].AWS == nil || repo.observed.Services[0].AWS.DeployJournal.Resources[types.ResourceKeyServiceSG].ID != "sg-partial" {
		t.Fatalf("checkpoint did not include partial provider state: %+v", repo.observed.Services)
	}
}

type failedEndpointRoutingProvider struct {
	stubCloudProvider
	err error
}

func (p failedEndpointRoutingProvider) EndpointDeployer(types.Endpoint, types.Service) EndpointDeployer {
	return failedEndpointRoutingDeployer{err: p.err}
}

type failedEndpointRoutingDeployer struct{ err error }

func (d failedEndpointRoutingDeployer) Deploy(context.Context, *NetworkDeployment) (*EndpointDeployment, error) {
	return &EndpointDeployment{ListenerRuleARN: "arn:partial-rule"}, d.err
}
func (failedEndpointRoutingDeployer) Delete(context.Context, *EndpointDeployment) error { return nil }

func TestEndpointRoutingFailureReportsCheckpointFailure(t *testing.T) {
	t.Chdir(t.TempDir())
	operationErr := errors.New("endpoint provider failure")
	checkpointErr := errors.New("state write failure")
	repo := &failingObservedStateRepository{Repository: repository.New(), err: checkpointErr}
	service := types.Service{ID: "srv-test"}
	endpoint := types.Endpoint{ID: "ept-test", Plan: types.EndpointConfig{Name: "endpoint", ServiceID: service.ID}}
	o := &Orchestrator{
		Project:      &types.Project{ID: "prj-test1234", Services: []types.Service{service}},
		StateProject: testObserved(&types.Project{ID: "prj-test1234"}),
		Providers:    map[common.Provider]CloudProvider{common.ProviderAWS: failedEndpointRoutingProvider{err: operationErr}},
	}
	attachTestWorkspace(o, repo)
	err := o.deployEndpointWithMode(context.Background(), endpoint, EndpointDeployModeBootstrapRouting)
	if !errors.Is(err, operationErr) || !errors.Is(err, checkpointErr) {
		t.Fatalf("expected provider and checkpoint errors, got %v", err)
	}
	if len(repo.observed.Endpoints) != 1 || repo.observed.Endpoints[0].AWS == nil || repo.observed.Endpoints[0].AWS.ListenerRuleARN != "arn:partial-rule" {
		t.Fatalf("checkpoint did not include partial endpoint state: %+v", repo.observed.Endpoints)
	}
}
