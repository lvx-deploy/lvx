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

	"lvx-deploy/internal/deploy/inflight"
	"lvx-deploy/internal/planner"
	"lvx-deploy/internal/repository"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

type retryingServiceDeleteProvider struct {
	stubCloudProvider
	asgGone          bool
	initiateCalls    int
	fullCalls        int
	failCleanupStep  string
	failureRemaining bool
	deletedSteps     map[string]bool
}

func (p *retryingServiceDeleteProvider) ServiceDeployer(service types.Service) ServiceDeployer {
	return &retryingServiceDeleteDeployer{provider: p, service: service}
}

func (p *retryingServiceDeleteProvider) CheckServiceASGDeletion(context.Context, string, string, string) (ServiceASGDeletionSnapshot, error) {
	return ServiceASGDeletionSnapshot{Gone: p.asgGone, Summary: "delete in progress"}, nil
}

type retryingServiceDeleteDeployer struct {
	provider *retryingServiceDeleteProvider
	service  types.Service
	mode     ServiceDeleteMode
	observer ServiceDeployStepObserver
}

func (d *retryingServiceDeleteDeployer) Deploy(context.Context, *NetworkDeployment) (*ServiceDeployment, error) {
	return nil, errors.New("unexpected service deploy")
}

func (d *retryingServiceDeleteDeployer) SetDeployMode(ServiceDeployMode) {}

func (d *retryingServiceDeleteDeployer) SetDeleteMode(mode ServiceDeleteMode) {
	d.mode = mode
}

func (d *retryingServiceDeleteDeployer) SetDeployStepObserver(observer ServiceDeployStepObserver) {
	d.observer = observer
}

func (d *retryingServiceDeleteDeployer) emit(step string, status state.Status, message, failure string) error {
	if d.observer == nil {
		return nil
	}
	return d.observer(deployment.StepEvent{
		StepKey:  step,
		StepName: types.ServiceStepDisplayName[step],
		Status:   status,
		Message:  message,
		Error:    failure,
	})
}

func (d *retryingServiceDeleteDeployer) Delete(context.Context, *ServiceDeployment) error {
	if d.mode == ServiceDeleteModeInitiateASG {
		d.provider.initiateCalls++
		if d.provider.asgGone {
			return d.emit(types.StepAWSServiceDeleteASG, state.StatusSkipped, "already absent", "")
		}
		return d.emit(types.StepAWSServiceDeleteASG, state.StatusRunning, "", "")
	}

	d.provider.fullCalls++
	steps := []string{
		types.StepAWSServiceDeleteLT,
		types.StepAWSServiceBootstrapListenerRuleDelete,
		types.StepAWSServiceDeleteTG,
		types.StepAWSServiceDeleteSG,
		types.StepAWSServiceDeleteIAM,
		types.StepAWSServiceAuthManifestDelete,
		types.StepAWSServiceLogsDelete,
	}
	for _, step := range steps {
		if d.provider.deletedSteps[step] {
			if err := d.emit(step, state.StatusSkipped, "already absent", ""); err != nil {
				return err
			}
			continue
		}
		if err := d.emit(step, state.StatusRunning, "", ""); err != nil {
			return err
		}
		if d.provider.failureRemaining && step == d.provider.failCleanupStep {
			d.provider.failureRemaining = false
			failure := "simulated cleanup failure"
			if err := d.emit(step, state.StatusFailed, "", failure); err != nil {
				return err
			}
			return &StepError{StepKey: step, Err: errors.New(failure)}
		}
		d.provider.deletedSteps[step] = true
		if err := d.emit(step, state.StatusSuccess, "", ""); err != nil {
			return err
		}
	}
	return d.emit(types.StepAWSServiceDeleteComplete, state.StatusSuccess, "", "")
}

func TestServiceDelete_DetachReloadClassifiesResumeAndConverges(t *testing.T) {
	t.Chdir(t.TempDir())
	repo := repository.New()
	writeServiceDeleteProjects(t, repo)
	provider := &retryingServiceDeleteProvider{deletedSteps: map[string]bool{}}

	o := readDeleteResumeOrchestrator(t, repo, provider)
	o.ServiceWaitPolicy = ServiceWaitNever
	if err := o.runServiceDeletePhase(context.Background()); err != nil {
		t.Fatalf("detach delete: %v", err)
	}
	if !o.DeployWatchDetached() || !o.finishAfterWatchDetach() {
		t.Fatal("non-waiting ASG deletion must stop later teardown phases")
	}

	persisted, err := repo.ReadState()
	if err != nil {
		t.Fatal(err)
	}
	if len(persisted.Services) != 1 || persisted.Services[0].Status != state.ServiceStatusDeleting {
		t.Fatalf("detached service state = %+v", persisted.Services)
	}
	journal := persisted.Services[0].AWS.DeployJournal
	if journal == nil || journal.Operation != state.OperationDelete || journal.Status != state.StatusRunning {
		t.Fatalf("detached service journal = %+v", journal)
	}
	failedPlan, err := repo.ReadPlan()
	if err != nil {
		t.Fatal(err)
	}
	if len(failedPlan.Services) != 1 || failedPlan.Services[0].OnDeploy != common.ActionDelete {
		t.Fatalf("detached delete lost plan intent: %+v", failedPlan.Services)
	}

	o = readDeleteResumeOrchestrator(t, repo, provider)
	report := inflight.DetectInFlight(o.Project)
	execPlan, err := o.BuildExecutionPlan(planner.ExecutionPlanOptions{Mode: planner.PlanModeLocal})
	if err != nil {
		t.Fatal(err)
	}
	if got := inflight.ClassifyDeploySession(execPlan, report, o.Project); got != inflight.SessionResume {
		t.Fatalf("detached service delete classified as %v, want resume; operations=%+v", got, execPlan.Operations)
	}

	provider.asgGone = true // AWS completed the same in-flight ASG deletion while detached.
	o.ServiceWaitPolicy = ServiceWaitAlways
	if err := o.runServiceDeletePhase(context.Background()); err != nil {
		t.Fatalf("resume delete: %v", err)
	}
	assertServiceRemovedFromFiles(t, repo)
	if provider.initiateCalls != 2 || provider.fullCalls != 1 {
		t.Fatalf("delete calls initiate=%d full=%d, want 2 audited initiations and 1 cleanup", provider.initiateCalls, provider.fullCalls)
	}
}

func TestCascadeResumeOnlyFinishesInFlightServices(t *testing.T) {
	t.Chdir(t.TempDir())
	repo := repository.New()
	writeServiceDeleteProjects(t, repo)
	provider := &retryingServiceDeleteProvider{deletedSteps: map[string]bool{}}
	o := readDeleteResumeOrchestrator(t, repo, provider)
	o.ServiceWaitPolicy = ServiceWaitNever
	if err := o.runServiceDeletePhase(context.Background()); err != nil {
		t.Fatal(err)
	}
	planned, err := repo.ReadPlan()
	if err != nil {
		t.Fatal(err)
	}
	planned.OnDeploy = common.ActionDelete
	planned.Images[0].OnDeploy = common.ActionDelete
	if err := repo.WritePlan(planned); err != nil {
		t.Fatal(err)
	}
	o = readDeleteResumeOrchestrator(t, repo, provider)
	o.ExecutionPlan, err = o.BuildExecutionPlan(planner.ExecutionPlanOptions{Mode: planner.PlanModeLocal})
	if err != nil {
		t.Fatal(err)
	}
	if got := inflight.ClassifyDeploySession(o.ExecutionPlan, inflight.DetectInFlight(o.Project), o.Project); got != inflight.SessionResume {
		t.Fatalf("cascade classified as %v: %+v", got, o.ExecutionPlan.Operations)
	}
	provider.asgGone = true
	o.ResumeMode = true
	o.ServiceWaitPolicy = ServiceWaitAlways
	if err := o.DeployPlan(context.Background()); err != nil {
		t.Fatal(err)
	}
	remaining, err := repo.ReadPlan()
	if err != nil {
		t.Fatal(err)
	}
	if len(remaining.Services) != 0 || remaining.OnDeploy != common.ActionDelete || len(remaining.Images) != 1 || remaining.Images[0].OnDeploy != common.ActionDelete {
		t.Fatalf("resume must leave later cascade deletes queued: %+v", remaining)
	}
}

func TestServiceDelete_CleanupFailurePersistsReloadsAndUsesLiveReadiness(t *testing.T) {
	t.Chdir(t.TempDir())
	repo := repository.New()
	writeServiceDeleteProjects(t, repo)
	provider := &retryingServiceDeleteProvider{
		asgGone: true, deletedSteps: map[string]bool{},
		failCleanupStep: types.StepAWSServiceDeleteTG, failureRemaining: true,
	}

	o := readDeleteResumeOrchestrator(t, repo, provider)
	o.ServiceWaitPolicy = ServiceWaitAlways
	if err := o.runServiceDeletePhase(context.Background()); err == nil || !containsError(err, "simulated cleanup failure") {
		t.Fatalf("first cleanup error = %v", err)
	}

	persisted, err := repo.ReadState()
	if err != nil {
		t.Fatal(err)
	}
	if len(persisted.Services) != 1 || persisted.Services[0].Status != state.ServiceStatusError {
		t.Fatalf("failed service state = %+v", persisted.Services)
	}
	journal := persisted.Services[0].AWS.DeployJournal
	if journal == nil || journal.Status != state.StatusFailed || journal.CurrentStep != types.StepAWSServiceDeleteTG {
		t.Fatalf("failed service journal = %+v", journal)
	}
	if got := journal.Steps[types.StepAWSServiceDeleteLT].Status; got != state.StatusSuccess {
		t.Fatalf("launch-template cleanup status = %q, want success", got)
	}
	failedPlan, err := repo.ReadPlan()
	if err != nil {
		t.Fatal(err)
	}
	if len(failedPlan.Services) != 1 || failedPlan.Services[0].OnDeploy != common.ActionDelete {
		t.Fatalf("failed service cleanup lost plan intent: %+v", failedPlan.Services)
	}

	o = readDeleteResumeOrchestrator(t, repo, provider)
	o.ServiceWaitPolicy = ServiceWaitAlways
	if err := o.runServiceDeletePhase(context.Background()); err != nil {
		t.Fatalf("retry cleanup: %v", err)
	}
	assertServiceRemovedFromFiles(t, repo)
	if provider.fullCalls != 2 || !provider.deletedSteps[types.StepAWSServiceLogsDelete] {
		t.Fatalf("cleanup did not converge through live readiness: calls=%d steps=%v", provider.fullCalls, provider.deletedSteps)
	}
}

type retryingEndpointDeleteProvider struct {
	stubCloudProvider
	calls               int
	listenerRuleDeleted bool
	failCertificateOnce bool
}

func (p *retryingEndpointDeleteProvider) EndpointDeployer(types.Endpoint, types.Service) EndpointDeployer {
	return &retryingEndpointDeleteDeployer{provider: p}
}

type retryingEndpointDeleteDeployer struct {
	provider *retryingEndpointDeleteProvider
	observer EndpointDeployStepObserver
}

func (d *retryingEndpointDeleteDeployer) Deploy(context.Context, *NetworkDeployment) (*EndpointDeployment, error) {
	return nil, errors.New("unexpected endpoint deploy")
}

func (d *retryingEndpointDeleteDeployer) SetDeployStepObserver(observer EndpointDeployStepObserver) {
	d.observer = observer
}

func (d *retryingEndpointDeleteDeployer) emit(step string, status state.Status, message, failure string) error {
	return d.observer(deployment.StepEvent{
		StepKey: step, StepName: types.EndpointStepDisplayName[step], Status: status, Message: message, Error: failure,
	})
}

func (d *retryingEndpointDeleteDeployer) Delete(context.Context, *EndpointDeployment) error {
	d.provider.calls++
	if err := d.emit(types.StepAWSEndpointDeleteStart, state.StatusRunning, "", ""); err != nil {
		return err
	}
	if d.provider.listenerRuleDeleted {
		if err := d.emit(types.StepAWSEndpointListenerRuleDelete, state.StatusSkipped, "already absent", ""); err != nil {
			return err
		}
	} else {
		if err := d.emit(types.StepAWSEndpointListenerRuleDelete, state.StatusRunning, "", ""); err != nil {
			return err
		}
		d.provider.listenerRuleDeleted = true
		if err := d.emit(types.StepAWSEndpointListenerRuleDelete, state.StatusSuccess, "", ""); err != nil {
			return err
		}
	}
	if err := d.emit(types.StepAWSEndpointCertificateRelease, state.StatusRunning, "", ""); err != nil {
		return err
	}
	if d.provider.failCertificateOnce {
		d.provider.failCertificateOnce = false
		failure := "simulated certificate release failure"
		if err := d.emit(types.StepAWSEndpointCertificateRelease, state.StatusFailed, "", failure); err != nil {
			return err
		}
		return &StepError{StepKey: types.StepAWSEndpointCertificateRelease, Err: errors.New(failure)}
	}
	if err := d.emit(types.StepAWSEndpointCertificateRelease, state.StatusSuccess, "", ""); err != nil {
		return err
	}
	return d.emit(types.StepAWSEndpointDeleteComplete, state.StatusSuccess, "", "")
}

func TestEndpointDelete_CertificateFailurePersistsReloadsAndConverges(t *testing.T) {
	t.Chdir(t.TempDir())
	repo := repository.New()
	writeEndpointDeleteProjects(t, repo)
	provider := &retryingEndpointDeleteProvider{failCertificateOnce: true}

	o := readDeleteResumeOrchestrator(t, repo, provider)
	if err := o.deleteEndpoints(context.Background()); err == nil || !containsError(err, "simulated certificate release failure") {
		t.Fatalf("first endpoint delete error = %v", err)
	}
	persisted, err := repo.ReadState()
	if err != nil {
		t.Fatal(err)
	}
	if len(persisted.Endpoints) != 1 || persisted.Endpoints[0].Status != state.EndpointStatusError {
		t.Fatalf("failed endpoint state = %+v", persisted.Endpoints)
	}
	journal := persisted.Endpoints[0].AWS.DeployJournal
	if journal == nil || journal.Status != state.StatusFailed || journal.CurrentStep != types.StepAWSEndpointCertificateRelease {
		t.Fatalf("failed endpoint journal = %+v", journal)
	}
	if got := journal.Steps[types.StepAWSEndpointListenerRuleDelete].Status; got != state.StatusSuccess {
		t.Fatalf("listener-rule delete status = %q, want success", got)
	}
	failedPlan, err := repo.ReadPlan()
	if err != nil {
		t.Fatal(err)
	}
	if len(failedPlan.Endpoints) != 1 || failedPlan.Endpoints[0].OnDeploy != common.ActionDelete {
		t.Fatalf("failed endpoint cleanup lost plan intent: %+v", failedPlan.Endpoints)
	}

	o = readDeleteResumeOrchestrator(t, repo, provider)
	if err := o.deleteEndpoints(context.Background()); err != nil {
		t.Fatalf("retry endpoint delete: %v", err)
	}
	planProject, err := repo.ReadPlan()
	if err != nil {
		t.Fatal(err)
	}
	stateProject, err := repo.ReadState()
	if err != nil {
		t.Fatal(err)
	}
	if len(planProject.Endpoints) != 0 || len(stateProject.Endpoints) != 0 || provider.calls != 2 {
		t.Fatalf("endpoint delete did not converge: plan=%+v state=%+v calls=%d", planProject.Endpoints, stateProject.Endpoints, provider.calls)
	}
}

func writeServiceDeleteProjects(t *testing.T, repo *repository.ProjectRepository) {
	t.Helper()
	const imageID = "img-delete01"
	network := plan.DefaultNetwork("", 0)
	network.Foundation.OnDeploy = common.ActionNoop
	if err := repo.WritePlan(plan.Project{
		ID:      "prj-delete01",
		Network: network,
		Images:  []plan.Image{{Component: plan.ComponentIDName(imageID, "bundle"), Resolved: &plan.ImageResolution{Fingerprint: "sha256:test"}}},
		Services: []plan.Service{{
			Component: plan.Component{ID: "srv-delete01", Name: "old-api", OnDeploy: common.ActionDelete},
			ImageID:   imageID, InstanceType: "g5.xlarge", TensorParallelSize: 1,
		}},
	}); err != nil {
		t.Fatal(err)
	}
	if err := repo.WriteState(state.Project{
		ID: "prj-delete01", Provider: assetDeleteStateProvider(),
		Images: []state.Image{{
			Component: state.ComponentIDName(imageID, "bundle"), Status: state.ImageStatusReady,
			Build: state.ImageBuild{Destination: state.ImageDestination{AMIID: "ami-test", ContainerPort: 8000, ListenPort: 8080}},
		}},
		Services: []state.Service{{
			Component: state.ComponentIDName("srv-delete01", "old-api"), Status: state.ServiceStatusActive,
		}},
	}); err != nil {
		t.Fatal(err)
	}
}

func writeEndpointDeleteProjects(t *testing.T, repo *repository.ProjectRepository) {
	t.Helper()
	if err := repo.WritePlan(plan.Project{
		ID: "prj-delete01", Network: plan.DefaultNetwork("", 0),
		Endpoints: []plan.Endpoint{{
			Component: plan.Component{ID: "ept-delete01", Name: "old-route", OnDeploy: common.ActionDelete},
			ServiceID: "srv-delete01", Hostname: "api.example.com", PathPrefix: "/",
		}},
	}); err != nil {
		t.Fatal(err)
	}
	if err := repo.WriteState(state.Project{
		ID: "prj-delete01", Provider: assetDeleteStateProvider(),
		Endpoints: []state.Endpoint{{
			Component: state.ComponentIDName("ept-delete01", "old-route"), Status: state.EndpointStatusActive,
			AWS: &state.EndpointAWS{
				Hostname: "api.example.com", ListenerRuleARN: "arn:rule", CertificateARN: "arn:cert",
			},
		}},
	}); err != nil {
		t.Fatal(err)
	}
}

func readDeleteResumeOrchestrator(t *testing.T, repo *repository.ProjectRepository, provider CloudProvider) *Orchestrator {
	t.Helper()
	stateProject, planProject, err := repo.ReadBothProjects()
	if err != nil {
		t.Fatal(err)
	}
	o, err := NewOrchestrator(&planProject, &stateProject)
	if err != nil {
		t.Fatal(err)
	}
	o.RegisterProvider(common.ProviderAWS, provider)
	o.renderer = render.NewRendererWithWriter(io.Discard)
	return o
}

func assertServiceRemovedFromFiles(t *testing.T, repo *repository.ProjectRepository) {
	t.Helper()
	planProject, err := repo.ReadPlan()
	if err != nil {
		t.Fatal(err)
	}
	stateProject, err := repo.ReadState()
	if err != nil {
		t.Fatal(err)
	}
	if len(planProject.Services) != 0 || len(stateProject.Services) != 0 {
		t.Fatalf("service remained after successful delete: plan=%+v state=%+v", planProject.Services, stateProject.Services)
	}
}
