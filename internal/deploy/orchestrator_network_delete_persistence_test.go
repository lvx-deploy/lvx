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
	"lvx-deploy/internal/deploy/deployment"
	"lvx-deploy/internal/deploy/render"
	"testing"

	"lvx-deploy/internal/repository"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

type checkpointingNetworkDeleteProvider struct {
	stubCloudProvider
	repo          *repository.ProjectRepository
	stepPersisted bool
	readErr       error
}

func (p *checkpointingNetworkDeleteProvider) NetworkDeployer(types.Network) NetworkDeployer {
	return &checkpointingNetworkDeleter{provider: p}
}

type checkpointingNetworkDeleter struct {
	provider *checkpointingNetworkDeleteProvider
	observer NetworkDeployStepObserver
}

func (*checkpointingNetworkDeleter) Deploy(context.Context) (*NetworkDeployment, error) {
	return nil, errors.New("unexpected network deploy")
}

func (*checkpointingNetworkDeleter) DeployFoundation(context.Context) (*NetworkDeployment, error) {
	return nil, errors.New("unexpected foundation deploy")
}

func (*checkpointingNetworkDeleter) FoundationRepairNeeded(context.Context) (bool, error) {
	return false, nil
}

func (*checkpointingNetworkDeleter) DeployEdge(context.Context, *NetworkDeployment) (*NetworkDeployment, error) {
	return nil, errors.New("unexpected edge deploy")
}

func (*checkpointingNetworkDeleter) DeleteEdge(context.Context, *NetworkDeployment) error {
	return errors.New("unexpected edge delete")
}

func (d *checkpointingNetworkDeleter) SetDeployStepObserver(observer NetworkDeployStepObserver) {
	d.observer = observer
}

func (d *checkpointingNetworkDeleter) Delete(ctx context.Context, _ *NetworkDeployment) error {
	if err := d.observer(ctx, deployment.StepEvent{
		StepKey:  types.StepAWSDeleteListenerHTTP,
		StepName: types.StepDisplayName[types.StepAWSDeleteListenerHTTP],
		Status:   state.StatusSuccess,
	}); err != nil {
		return err
	}

	persisted, err := d.provider.repo.ReadState()
	if err != nil {
		d.provider.readErr = err
	} else if persisted.Network.AWS != nil && persisted.Network.AWS.DeployJournal != nil {
		step := persisted.Network.AWS.DeployJournal.Steps[types.StepAWSDeleteListenerHTTP]
		d.provider.stepPersisted = step.Status == state.StatusSuccess
	}

	return &StepError{StepKey: types.StepAWSDeleteALB, Err: errors.New("injected delete interruption")}
}

func TestNetworkFoundationDeletePersistsEachCompletedStep(t *testing.T) {
	t.Chdir(t.TempDir())
	repo := repository.New()
	networkPlan := plan.DefaultNetwork("", 0)
	networkPlan.Foundation.OnDeploy = common.ActionDelete
	networkPlan.Edge.OnDeploy = common.ActionDelete
	if err := repo.WritePlan(plan.Project{ID: "prj-network1", Network: networkPlan}); err != nil {
		t.Fatal(err)
	}
	if err := repo.WriteState(state.Project{
		ID: "prj-network1",
		Provider: state.ProjectProvider{AWS: &state.ProviderAWS{
			Region: "us-west-2",
		}},
		Network: state.Network{
			Status: state.NetworkStatusReady,
			AWS: &state.NetworkAWS{
				Foundation: state.NetworkAWSFoundation{
					VPC: state.NetworkVPC{ID: "vpc-test", CIDR: plan.DefaultNetworkCIDR},
				},
				Edge: state.NetworkAWSEdge{
					LoadBalancer: &state.NetworkLoadBalancer{ARN: "arn:aws:elasticloadbalancing:test"},
				},
			},
		},
	}); err != nil {
		t.Fatal(err)
	}

	stateProject, planProject, err := repo.ReadBothProjects()
	if err != nil {
		t.Fatal(err)
	}
	orchestrator, err := NewOrchestrator(&planProject, &stateProject)
	if err != nil {
		t.Fatal(err)
	}
	provider := &checkpointingNetworkDeleteProvider{repo: repo}
	orchestrator.RegisterProvider(common.ProviderAWS, provider)
	orchestrator.renderer = render.NewRendererWithWriter(io.Discard)

	err = orchestrator.deployNetworkDelete(context.Background(), orchestrator.Project.Network)
	if err == nil || !containsError(err, "injected delete interruption") {
		t.Fatalf("delete error = %v", err)
	}
	if provider.readErr != nil {
		t.Fatalf("read persisted checkpoint: %v", provider.readErr)
	}
	if !provider.stepPersisted {
		t.Fatal("completed network delete step was not persisted before the next step")
	}
}
