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
	"bytes"
	"context"
	"errors"
	"lvx-deploy/internal/deploy/deployment"
	"lvx-deploy/internal/deploy/render"
	"os"
	"strings"
	"testing"
	"time"

	"lvx-deploy/internal/defaults"
	"lvx-deploy/internal/planner"
	"lvx-deploy/internal/repository"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
	plantypes "lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

type projectCascadeTestProvider struct {
	stubCloudProvider
	calls           []string
	networkFailures int
	shellErr        error
}

func (p *projectCascadeTestProvider) NetworkDeployer(types.Network) NetworkDeployer {
	return &projectCascadeTestNetworkDeployer{provider: p}
}

func (p *projectCascadeTestProvider) DrainStagingWorkers(context.Context, *state.Project) error {
	p.calls = append(p.calls, "drain-staging")
	return nil
}

func (p *projectCascadeTestProvider) DeleteProjectShell(_ context.Context, project *state.Project, observer ProjectShellDeleteStepObserver) error {
	p.calls = append(p.calls, "project-shell")
	if p.shellErr != nil {
		if observer != nil {
			if err := observer(deployment.StepEvent{
				StepKey:  types.StepAWSProjectStorageDelete,
				StepName: "Delete project storage",
				Status:   state.StatusFailed,
				Error:    p.shellErr.Error(),
			}); err != nil {
				return err
			}
		}
		return p.shellErr
	}

	if observer != nil {
		if err := observer(deployment.StepEvent{
			StepKey:  types.StepAWSProjectStorageDelete,
			StepName: "Delete project storage",
			Status:   state.StatusSuccess,
		}); err != nil {
			return err
		}
		if err := observer(deployment.StepEvent{
			StepKey:  types.StepAWSProjectDeleteComplete,
			StepName: "Complete project deletion",
			Status:   state.StatusSuccess,
		}); err != nil {
			return err
		}
	}

	if project != nil && project.Provider.AWS != nil {
		aws := project.Provider.AWS
		aws.Storage = state.Storage{}
		aws.TempEC2Workers = state.StagingWorkers{}
		aws.ModelWorkerInfra = state.WorkerInfra{}
		aws.ImageBuildWorkerInfra = state.WorkerInfra{}
		aws.BootstrapStackName = ""
		aws.BootstrapTemplateVersion = ""
		aws.AutomationRoleARN = ""
		aws.OperatorRoleARNs = nil
		aws.SessionRoleARN = ""
		aws.SessionInstanceProfileARN = ""
	}
	return nil
}

type projectCascadeTestNetworkDeployer struct {
	provider *projectCascadeTestProvider
}

func (*projectCascadeTestNetworkDeployer) Deploy(context.Context) (*NetworkDeployment, error) {
	return nil, nil
}

func (*projectCascadeTestNetworkDeployer) DeployFoundation(context.Context) (*NetworkDeployment, error) {
	return nil, nil
}

func (*projectCascadeTestNetworkDeployer) FoundationRepairNeeded(context.Context) (bool, error) {
	return false, nil
}

func (*projectCascadeTestNetworkDeployer) DeployEdge(context.Context, *NetworkDeployment) (*NetworkDeployment, error) {
	return nil, nil
}

func (*projectCascadeTestNetworkDeployer) DeleteEdge(context.Context, *NetworkDeployment) error {
	return nil
}

func (d *projectCascadeTestNetworkDeployer) Delete(context.Context, *NetworkDeployment) error {
	d.provider.calls = append(d.provider.calls, "network")
	if d.provider.networkFailures > 0 {
		d.provider.networkFailures--
		return errors.New("injected network delete failure")
	}
	return nil
}

func TestDeployPlan_ProjectCascadeDeletesNetworkThenShellInOneInvocation(t *testing.T) {
	t.Chdir(t.TempDir())
	writeProjectCascadeFixture(t)

	provider := &projectCascadeTestProvider{}
	var output bytes.Buffer
	orchestrator := projectCascadeOrchestratorFromDisk(t, provider, &output, true)

	if err := orchestrator.DeployPlan(context.Background()); err != nil {
		t.Fatal(err)
	}
	assertProjectCascadeCalls(t, provider.calls)

	got := output.String()
	shellDone := strings.Index(got, "Project shell deleted successfully")
	footer := strings.Index(got, "Deployment complete!")
	if shellDone < 0 || footer < 0 || shellDone > footer {
		t.Fatalf("completion footer must follow project shell success:\n%s", got)
	}

	repo := repository.New()
	planProject, err := repo.ReadPlan()
	if err != nil {
		t.Fatal(err)
	}
	if planProject.OnDeploy != "" {
		t.Fatalf("project delete intent remained after success: %q", planProject.OnDeploy)
	}
	if planProject.Network.Foundation.OnDeploy != "" || planProject.Network.Edge.OnDeploy != "" {
		t.Fatalf("network delete intent remained after success: %+v", planProject.Network)
	}

	stateProject, err := repo.ReadState()
	if err != nil {
		t.Fatal(err)
	}
	if stateProject.Network.Deployed() {
		t.Fatalf("network remained in serialized state: %+v", stateProject.Network)
	}
	if stateProject.Provider.AWS == nil {
		t.Fatal("expected retained AWS state envelope")
	}
	if stateProject.Provider.AWS.Storage.BucketName != "" || stateProject.Provider.AWS.Storage.DeployJournal != nil {
		t.Fatalf("project storage state was not cleared: %+v", stateProject.Provider.AWS.Storage)
	}
	if stateProject.Provider.AWS.ModelWorkerInfra.Configured() || stateProject.Provider.AWS.ImageBuildWorkerInfra.Configured() {
		t.Fatal("worker infrastructure remained after project shell success")
	}

	rawState, err := os.ReadFile("lvx-state.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(rawState, []byte("deploy_journal:")) {
		t.Fatalf("settled delete journal remained in serialized state:\n%s", rawState)
	}
}

func TestProjectShellDeleteClearsImplicitModelPlaceholdersOnlyAfterSuccess(t *testing.T) {
	t.Chdir(t.TempDir())
	writeProjectCascadeFixture(t)
	repo := repository.New()
	observed, err := repo.ReadState()
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	observed.Models = []state.Model{
		{Component: state.ComponentID("mdl-test1234"), Status: state.ModelStatusError, Staging: state.ModelStaging{Error: &common.StagingError{Message: "InsufficientInstanceCapacity"}}},
		{Component: state.ComponentID("mdl-test5678"), Status: state.ModelStatusStaging, Staging: state.ModelStaging{UpdatedAt: &now}},
	}
	if err := repo.WriteState(observed); err != nil {
		t.Fatal(err)
	}
	provider := &projectCascadeTestProvider{shellErr: errors.New("injected shell failure")}
	first := projectCascadeOrchestratorFromDisk(t, provider, &bytes.Buffer{}, true)
	if err := first.DeployPlan(context.Background()); err == nil {
		t.Fatal("expected shell failure")
	}
	afterFailure, err := repo.ReadState()
	if err != nil || len(afterFailure.Models) != 2 || afterFailure.Models[1].Status != state.ModelStatusStaging {
		t.Fatalf("failed cleanup discarded model state: %v %+v", err, afterFailure.Models)
	}
	provider.shellErr = nil
	stateProject, planProject, err := repo.ReadBothProjects()
	if err != nil {
		t.Fatal(err)
	}
	second, err := NewOrchestrator(&planProject, &stateProject)
	if err != nil {
		t.Fatal(err)
	}
	second.ExecutionPlan, err = second.BuildExecutionPlan(planner.ExecutionPlanOptions{Mode: planner.PlanModeLocal})
	if err != nil {
		t.Fatal(err)
	}
	second.KeepLocal = true
	second.RegisterProvider(common.ProviderAWS, provider)
	second.SetRenderer(render.NewRendererWithWriter(&bytes.Buffer{}).WithInteractive(false).WithLiveFooter(false))
	if err := second.DeployPlan(context.Background()); err != nil {
		t.Fatal(err)
	}
	afterSuccess, err := repo.ReadState()
	if err != nil || len(afterSuccess.Models) != 0 {
		t.Fatalf("resource-free failed model placeholder remained: %v %+v", err, afterSuccess.Models)
	}
}

func TestProjectShellPreservesStagingEvidence(t *testing.T) {
	now := time.Now().UTC()
	for name, staging := range map[string]state.ModelStaging{
		"task":        {TaskID: "task"},
		"queue":       {QueueURI: "queue"},
		"queued":      {Status: common.StagingTaskStatusQueued},
		"start":       {StartedAt: &now},
		"progress":    {Progress: common.StagingProgress{Percent: 1}},
		"destination": {Destination: common.StagingDestinationS3{Prefix: "weights/"}},
	} {
		t.Run(name, func(t *testing.T) {
			m := state.Model{Component: state.ComponentID("mdl-test1234"), Status: state.ModelStatusStaging, Staging: staging}
			if implicitModelPlaceholder(m) {
				t.Fatal("discarded evidence of staging")
			}
		})
	}
}

func TestProjectShellPreservesOwnedOrActiveModelState(t *testing.T) {
	models := []state.Model{
		{Component: state.Component{ID: "mdl-explicit"}, Status: state.ModelStatusError},
		{Component: state.Component{ID: "mdl-image"}, Status: state.ModelStatusError},
		{Component: state.Component{ID: "mdl-active"}, Status: state.ModelStatusError, Staging: state.ModelStaging{TaskID: "tsk-active"}},
		{Component: state.Component{ID: "mdl-artifact"}, Status: state.ModelStatusError, Staging: state.ModelStaging{Destination: common.StagingDestinationS3{BucketName: "bucket"}}},
		{Component: state.Component{ID: "mdl-ready"}, Status: state.ModelStatusReady},
		{Component: state.ComponentID("mdl-journal"), Status: state.ModelStatusStaging, AWS: &state.ModelAWS{DeployJournal: &state.AWSDeployJournal{}}},
		{Component: state.ComponentID("mdl-pending"), Status: state.ModelStatusStaging},
	}
	o := &Orchestrator{
		Project: &types.Project{Assets: types.ProjectAssets{
			Models: []plantypes.Model{{Component: plantypes.Component{ID: "mdl-explicit"}}},
			Images: []plantypes.Image{{ModelID: "mdl-image"}, {ModelID: "mdl-pending"}},
		}},
		StateProject: &state.Project{Models: models},
	}
	o.clearImplicitModelPlaceholders()
	if len(o.StateProject.Models) != len(models) {
		t.Fatal("owned or active model state was removed")
	}
}

func TestDeployPlan_ProjectCascadeResumesAfterEarlierDeleteFailure(t *testing.T) {
	t.Chdir(t.TempDir())
	writeProjectCascadeFixture(t)

	provider := &projectCascadeTestProvider{networkFailures: 1}
	var firstOutput bytes.Buffer
	first := projectCascadeOrchestratorFromDisk(t, provider, &firstOutput, true)
	if err := first.DeployPlan(context.Background()); err == nil {
		t.Fatal("expected injected network delete failure")
	}
	if strings.Contains(firstOutput.String(), "Deployment complete") {
		t.Fatalf("failed cascade printed a completion footer:\n%s", firstOutput.String())
	}
	if containsString(provider.calls, "project-shell") {
		t.Fatalf("project shell ran after failed network delete: %v", provider.calls)
	}

	failedState, err := repository.New().ReadState()
	if err != nil {
		t.Fatal(err)
	}
	if failedState.Network.AWS == nil || failedState.Network.AWS.DeployJournal == nil ||
		failedState.Network.AWS.DeployJournal.Status != state.StatusFailed {
		t.Fatalf("failed network journal was not persisted: %+v", failedState.Network.AWS)
	}

	var resumedOutput bytes.Buffer
	resumed := projectCascadeOrchestratorFromDisk(t, provider, &resumedOutput, true)
	if err := resumed.DeployPlan(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := provider.calls; len(got) != 5 || got[1] != "network" || got[3] != "network" || got[4] != "project-shell" {
		t.Fatalf("unexpected failure/resume call order: %v", got)
	}
	if !strings.Contains(resumedOutput.String(), "Deployment complete!") {
		t.Fatalf("resumed cascade did not complete:\n%s", resumedOutput.String())
	}
}

func TestDeployPlan_ProjectShellFailureKeepsLocalFilesAndSuppressesFooter(t *testing.T) {
	t.Chdir(t.TempDir())
	writeProjectCascadeFixture(t)

	provider := &projectCascadeTestProvider{shellErr: errors.New("injected project shell failure")}
	var output bytes.Buffer
	orchestrator := projectCascadeOrchestratorFromDisk(t, provider, &output, false)
	if err := orchestrator.DeployPlan(context.Background()); err == nil {
		t.Fatal("expected injected project shell failure")
	}
	for _, path := range []string{"lvx-plan.yaml", "lvx-state.yaml"} {
		if _, err := os.Stat(path); err != nil {
			t.Fatalf("%s should remain after failed cloud cleanup: %v", path, err)
		}
	}
	got := output.String()
	if strings.Contains(got, "Deployment complete") || strings.Contains(got, "Removed local lvx-plan.yaml") {
		t.Fatalf("failed shell delete claimed completion or purged local files:\n%s", got)
	}
}

func TestDeployPlan_ProjectShellSuccessPurgesLocalFilesByDefault(t *testing.T) {
	t.Chdir(t.TempDir())
	writeProjectCascadeFixture(t)

	provider := &projectCascadeTestProvider{}
	var output bytes.Buffer
	orchestrator := projectCascadeOrchestratorFromDisk(t, provider, &output, false)
	if err := orchestrator.DeployPlan(context.Background()); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"lvx-plan.yaml", "lvx-state.yaml"} {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatalf("expected %s to be purged after successful cloud cleanup, stat err = %v", path, err)
		}
	}

	got := output.String()
	shellDone := strings.Index(got, "Project shell deleted successfully")
	localPurged := strings.Index(got, "Removed local lvx-plan.yaml and lvx-state.yaml")
	footer := strings.Index(got, "Deployment complete!")
	if shellDone < 0 || localPurged < shellDone || footer < localPurged {
		t.Fatalf("expected cloud success, local purge, then completion footer:\n%s", got)
	}
}

func projectCascadeOrchestratorFromDisk(
	t *testing.T,
	provider *projectCascadeTestProvider,
	output *bytes.Buffer,
	keepLocal bool,
) *Orchestrator {
	t.Helper()
	repo := repository.New()
	stateProject, planProject, err := repo.ReadBothProjects()
	if err != nil {
		t.Fatal(err)
	}
	orchestrator, err := NewOrchestrator(&planProject, &stateProject)
	if err != nil {
		t.Fatal(err)
	}
	executionPlan, err := orchestrator.BuildExecutionPlan(
		planner.ExecutionPlanOptions{Mode: planner.PlanModeLocal},
	)
	if err != nil {
		t.Fatal(err)
	}
	if !executionPlan.HasNetworkDestroy() || !executionPlan.HasProjectShellDelete() {
		t.Fatalf("cascade plan missing network or project shell delete: %+v", executionPlan.Diff)
	}
	orchestrator.ExecutionPlan = executionPlan
	orchestrator.KeepLocal = keepLocal
	orchestrator.RegisterProvider(common.ProviderAWS, provider)
	orchestrator.SetRenderer(render.NewRendererWithWriter(output).WithInteractive(false).WithLiveFooter(false))
	return orchestrator
}

func writeProjectCascadeFixture(t *testing.T) {
	t.Helper()
	enabled := true
	repo := repository.New()
	if err := repo.WritePlan(plantypes.Project{
		ID:       "prj-test1234",
		Name:     "cascade-test",
		OnDeploy: common.ActionDelete,
		Provider: plantypes.Provider{AWS: &plantypes.ProviderAWS{Region: "us-west-2"}},
		Network: plantypes.Network{
			Foundation: plantypes.NetworkFoundation{
				OnDeploy:  common.ActionDelete,
				Enabled:   &enabled,
				Cidr:      plantypes.DefaultNetworkCIDR,
				ZoneCount: plantypes.DefaultNetworkZoneCount,
			},
			Edge: plantypes.NetworkEdge{
				OnDeploy: common.ActionDelete,
				Enabled:  true,
				WAF: plantypes.NetworkEdgeWAF{
					RateLimitPerFiveMin: defaults.DefaultEdgeWAFRateLimitPerFiveMin,
				},
			},
		},
	}); err != nil {
		t.Fatal(err)
	}
	if err := repo.WriteState(state.Project{
		ID:   "prj-test1234",
		Name: "cascade-test",
		Provider: state.ProjectProvider{AWS: &state.ProviderAWS{
			Region:                   "us-west-2",
			AccountID:                "123456789012",
			BootstrapStackName:       "lvx-bootstrap",
			AutomationRoleARN:        "arn:aws:iam::123456789012:role/LvxDeployAutomationRole",
			Storage:                  state.Storage{BucketName: "lvx-project-bucket"},
			ModelWorkerInfra:         state.WorkerInfra{IAMRoleName: "model-worker", SGID: "sg-model"},
			ImageBuildWorkerInfra:    state.WorkerInfra{IAMRoleName: "image-worker", SGID: "sg-image"},
			OperatorRoleARNs:         []string{"arn:aws:iam::123456789012:role/operator"},
			SessionRoleARN:           "arn:aws:iam::123456789012:role/session",
			BootstrapTemplateVersion: "1",
		}},
		Network: state.Network{
			Status: state.NetworkStatusReady,
			AWS: &state.NetworkAWS{
				Foundation: state.NetworkAWSFoundation{
					Readiness: state.NetworkFoundationReadiness{PublicRouting: state.PublicRoutingReady},
					VPC:       state.NetworkVPC{ID: "vpc-test", Status: state.ResourceNodeStatusReady},
					IGW:       state.NetworkIGW{ID: "igw-test", Status: state.ResourceNodeStatusReady},
					AZCount:   plantypes.DefaultNetworkZoneCount,
					Subnets: []state.NetworkSubnet{
						{ID: "subnet-1", Public: true, Status: state.ResourceNodeStatusReady},
						{ID: "subnet-2", Public: true, Status: state.ResourceNodeStatusReady},
					},
					RouteTables: []state.NetworkRouteTable{
						{ID: "rtb-1", Public: true, Status: state.ResourceNodeStatusReady},
					},
				},
				Edge: state.NetworkAWSEdge{
					LoadBalancer: &state.NetworkLoadBalancer{ARN: "arn:aws:elasticloadbalancing:us-west-2:123456789012:loadbalancer/app/test"},
				},
			},
		},
	}); err != nil {
		t.Fatal(err)
	}
}

func assertProjectCascadeCalls(t *testing.T, got []string) {
	t.Helper()
	want := []string{"drain-staging", "network", "project-shell"}
	if len(got) != len(want) {
		t.Fatalf("cascade calls = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("cascade calls = %v, want %v", got, want)
		}
	}
}
