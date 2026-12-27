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

func activeSnapshotQueue() common.StagingQueue {
	return common.StagingQueue{
		Worker: &common.StagingWorkerSnapshot{InstanceID: "i-before", Status: common.StagingWorkerStatusRunning,
			Error: &common.StagingError{Diagnostics: []string{"before"}}},
		Tasks: []common.StagingTask{{Status: common.StagingTaskStatusRunning,
			Source:      common.StagingTaskSource{HuggingFace: &common.ModelSourceHuggingFace{SafetensorsParametersByDtype: map[string]int64{"F16": 1}}},
			Destination: common.StagingTaskDestination{AMI: &common.StagingDestinationAMI{RootSnapshotIDs: []string{"snap-before"}, ContainerStartCommand: []string{"before"}}},
		}},
	}
}

func TestObservedProviderDoesNotAliasConstructorInput(t *testing.T) {
	input := state.Project{ID: "prj-test1234", Provider: state.ProjectProvider{AWS: &state.ProviderAWS{
		OperatorRoleARNs: []string{"role-before"},
		Storage:          state.Storage{DeployJournal: &state.AWSDeployJournal{Resources: map[string]state.AWSDeployResource{"bucket": {ID: "before"}}}},
		TempEC2Workers:   state.StagingWorkers{ModelStaging: activeSnapshotQueue()},
	}}}
	o, err := NewOrchestrator(&plan.Project{ID: input.ID}, &input)
	if err != nil {
		t.Fatal(err)
	}
	input.Provider.AWS.OperatorRoleARNs[0] = "input"
	input.Provider.AWS.Storage.DeployJournal.Resources["bucket"] = state.AWSDeployResource{ID: "input"}
	input.Provider.AWS.TempEC2Workers.ModelStaging.Worker.Error.Diagnostics[0] = "input"
	input.Provider.AWS.TempEC2Workers.ModelStaging.Tasks[0].Source.HuggingFace.SafetensorsParametersByDtype["F16"] = 2
	got := o.StateProject.Provider.AWS
	if got.OperatorRoleARNs[0] != "role-before" || got.Storage.DeployJournal.Resources["bucket"].ID != "before" || got.TempEC2Workers.ModelStaging.Worker.Error.Diagnostics[0] != "before" || got.TempEC2Workers.ModelStaging.Tasks[0].Source.HuggingFace.SafetensorsParametersByDtype["F16"] != 1 {
		t.Fatal("input aliases the observed provider state")
	}
	if o.Project.StateProvider.AWS == got || o.Project.StateProvider.AWS.OperatorRoleARNs[0] != "role-before" {
		t.Fatal("provider-facing view is not an isolated copy of observed state")
	}
	o.Project.StateProvider.AWS.OperatorRoleARNs[0] = "view"
	o.Project.StateProvider.AWS.TempEC2Workers.ModelStaging.Tasks[0].Source.HuggingFace.SafetensorsParametersByDtype["F16"] = 3
	if got.OperatorRoleARNs[0] != "role-before" || got.TempEC2Workers.ModelStaging.Tasks[0].Source.HuggingFace.SafetensorsParametersByDtype["F16"] != 1 {
		t.Fatal("provider-facing view aliases observed provider state")
	}
}

func TestStoreModelStagingQueueCopiesProviderResult(t *testing.T) {
	o := &Orchestrator{StateProject: testObserved(&types.Project{StateProvider: state.ProjectProvider{AWS: &state.ProviderAWS{}}})}
	attachTestWorkspace(o, nil)
	queue := activeSnapshotQueue()
	o.storeModelStagingQueue(&queue)
	queue.Worker.InstanceID = "i-input"
	queue.Tasks[0].Source.HuggingFace.SafetensorsParametersByDtype["F16"] = 2
	queue.Tasks[0].Destination.AMI.RootSnapshotIDs[0] = "snap-input"
	got := o.StateProject.Provider.AWS.TempEC2Workers.ModelStaging
	if got.Worker.InstanceID != "i-before" || got.Tasks[0].Source.HuggingFace.SafetensorsParametersByDtype["F16"] != 1 || got.Tasks[0].Destination.AMI.RootSnapshotIDs[0] != "snap-before" {
		t.Fatal("stored staging queue aliases the provider result")
	}
}

type replacingStagingProvider struct{}

func (replacingStagingProvider) Name() string { return "staging" }
func (replacingStagingProvider) ReconcileProjectStaging(_ context.Context, observed *state.Project) error {
	observed.Provider.AWS = &state.ProviderAWS{Storage: state.Storage{BucketName: "new-bucket"}}
	return nil
}
func (replacingStagingProvider) DrainStagingWorkers(_ context.Context, observed *state.Project) error {
	observed.Provider.AWS = &state.ProviderAWS{Storage: state.Storage{BucketName: "drained-bucket"}}
	return nil
}

func TestReconcileStagingRefreshesProviderReference(t *testing.T) {
	o, err := NewOrchestrator(&plan.Project{ID: "prj-test1234"}, &state.Project{ID: "prj-test1234"})
	if err != nil {
		t.Fatal(err)
	}
	o.RegisterProvider(common.ProviderAWS, replacingStagingProvider{})
	providerProject := o.Project
	if err := o.reconcileStaging(context.Background()); err != nil {
		t.Fatal(err)
	}
	if o.Project != providerProject || providerProject.StateProvider.AWS == o.StateProject.Provider.AWS || providerProject.StateProvider.AWS.Storage.BucketName != "new-bucket" {
		t.Fatal("provider-facing project did not receive reconciled provider state")
	}
	if err := o.drainStagingWorkersForNetworkDelete(context.Background()); err != nil {
		t.Fatal(err)
	}
	if providerProject.StateProvider.AWS == o.StateProject.Provider.AWS || providerProject.StateProvider.AWS.Storage.BucketName != "drained-bucket" {
		t.Fatal("provider-facing project did not receive drained provider state")
	}
}

type failingStagingProvider struct{ err error }

func (failingStagingProvider) Name() string { return "staging" }
func (p failingStagingProvider) ReconcileProjectStaging(_ context.Context, observed *state.Project) error {
	observed.Provider.AWS.TempEC2Workers.ModelStaging.Worker.InstanceID = "i-partial"
	observed.Models[0].Source.HuggingFace.SafetensorsParametersByDtype["F16"] = 9
	observed.Images[0].Build.Destination.RootSnapshotIDs[0] = "snap-partial"
	return p.err
}

func TestReconcileStagingFailureDoesNotMutateObservedState(t *testing.T) {
	input := state.Project{ID: "prj-test1234",
		Provider: state.ProjectProvider{AWS: &state.ProviderAWS{TempEC2Workers: state.StagingWorkers{ModelStaging: activeSnapshotQueue()}}},
		Models: []state.Model{{Component: state.ComponentID("mdl-only"), Source: common.ModelSource{HuggingFace: &common.ModelSourceHuggingFace{
			SafetensorsParametersByDtype: map[string]int64{"F16": 1},
		}}}},
		Images: []state.Image{{Component: state.ComponentID("img-only"), Build: state.ImageBuild{Destination: state.ImageDestination{RootSnapshotIDs: []string{"snap-before"}}}}},
	}
	o, err := NewOrchestrator(&plan.Project{ID: input.ID}, &input)
	if err != nil {
		t.Fatal(err)
	}
	cause := errors.New("reconciliation failed")
	o.RegisterProvider(common.ProviderAWS, failingStagingProvider{err: cause})
	if err := o.reconcileStaging(context.Background()); !errors.Is(err, cause) {
		t.Fatalf("reconciliation error = %v", err)
	}
	provider := o.StateProject.Provider.AWS
	if provider.TempEC2Workers.ModelStaging.Worker.InstanceID != "i-before" || o.StateProject.Models[0].Source.HuggingFace.SafetensorsParametersByDtype["F16"] != 1 || o.StateProject.Images[0].Build.Destination.RootSnapshotIDs[0] != "snap-before" {
		t.Fatal("failed reconciliation changed observed state")
	}
	if o.Project.StateProvider.AWS == provider || o.Project.StateProvider.AWS.TempEC2Workers.ModelStaging.Worker.InstanceID != "i-before" {
		t.Fatal("failed reconciliation changed the isolated provider-facing view")
	}
}

type partialDrainProvider struct {
	err     error
	working *state.Project
}

func (p *partialDrainProvider) Name() string { return "drain" }
func (p *partialDrainProvider) DrainStagingWorkers(_ context.Context, working *state.Project) error {
	p.working = working
	working.Provider.AWS.Storage.BucketName = "bucket-after"
	working.Images[0].Build.Destination.Fingerprint = "fingerprint-after"
	return p.err
}

func TestDrainWorkerPartialResultIsCheckpointedAndIsolated(t *testing.T) {
	t.Chdir(t.TempDir())
	repo := repository.New()
	input := state.Project{ID: "prj-test1234", Provider: state.ProjectProvider{AWS: &state.ProviderAWS{Storage: state.Storage{BucketName: "bucket-before"}}}, Images: []state.Image{{Component: state.ComponentID("img-test")}}}
	o, err := NewOrchestrator(&plan.Project{ID: input.ID}, &input, WithRepository(repo))
	if err != nil {
		t.Fatal(err)
	}
	cause := errors.New("drain interrupted")
	provider := &partialDrainProvider{err: cause}
	o.RegisterProvider(common.ProviderAWS, provider)
	if err := o.drainStagingWorkersForNetworkDelete(context.Background()); !errors.Is(err, cause) {
		t.Fatalf("drain error = %v", err)
	}
	persisted, err := repo.ReadState()
	if err != nil {
		t.Fatal(err)
	}
	if persisted.Provider.AWS.Storage.BucketName != "bucket-after" || persisted.Images[0].Build.Destination.Fingerprint != "fingerprint-after" {
		t.Fatalf("partial result not checkpointed: %+v", persisted)
	}
	provider.working.Provider.AWS.Storage.BucketName = "bucket-mutated"
	provider.working.Images[0].Build.Destination.Fingerprint = "fingerprint-mutated"
	if o.StateProject.Provider.AWS.Storage.BucketName != "bucket-after" || o.StateProject.Images[0].Build.Destination.Fingerprint != "fingerprint-after" {
		t.Fatal("drain working state aliases observed state")
	}
}

type retainingStagingProvider struct{ working *state.Project }

func (p *retainingStagingProvider) Name() string { return "retaining-staging" }
func (p *retainingStagingProvider) ReconcileProjectStaging(_ context.Context, working *state.Project) error {
	p.working = working
	working.Network.AWS.Foundation.VPC.ID = "vpc-provider"
	working.Services[0].AWS.DeployJournal.Resources["service"] = state.AWSDeployResource{ID: "service-provider"}
	working.Models[0].Source.HuggingFace.SafetensorsParametersByDtype["F16"] = 2
	return nil
}

func TestReconcileStagingIsolatesEntireWorkingProject(t *testing.T) {
	input := state.Project{ID: "prj-test1234", Network: state.Network{Status: state.NetworkStatusReady, AWS: &state.NetworkAWS{Foundation: state.NetworkAWSFoundation{VPC: state.NetworkVPC{ID: "vpc-original"}}}},
		Services: []state.Service{{Component: state.ComponentID("srv-only"), AWS: &state.ServiceAWS{DeployJournal: &state.AWSDeployJournal{Resources: map[string]state.AWSDeployResource{"service": {ID: "service-original"}}}}}},
		Models:   []state.Model{{Component: state.ComponentID("mdl-only"), Source: common.ModelSource{HuggingFace: &common.ModelSourceHuggingFace{SafetensorsParametersByDtype: map[string]int64{"F16": 1}}}}},
	}
	o, err := NewOrchestrator(&plan.Project{ID: input.ID}, &input)
	if err != nil {
		t.Fatal(err)
	}
	provider := &retainingStagingProvider{}
	o.RegisterProvider(common.ProviderAWS, provider)
	if err := o.reconcileStaging(context.Background()); err != nil {
		t.Fatal(err)
	}
	if o.StateProject.Network.AWS.Foundation.VPC.ID != "vpc-original" || o.StateProject.Services[0].AWS.DeployJournal.Resources["service"].ID != "service-original" || o.StateProject.Models[0].Source.HuggingFace.SafetensorsParametersByDtype["F16"] != 2 {
		t.Fatal("reconciliation changed unrelated observed state or lost the model result")
	}
	provider.working.Models[0].Source.HuggingFace.SafetensorsParametersByDtype["F16"] = 9
	if o.StateProject.Models[0].Source.HuggingFace.SafetensorsParametersByDtype["F16"] != 2 {
		t.Fatal("provider retained a mutable reference to observed assets")
	}
}
