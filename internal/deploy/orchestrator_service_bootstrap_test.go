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
	"errors"
	"io"
	"lvx-deploy/internal/deploy/deployment"
	"lvx-deploy/internal/deploy/render"
	"strings"
	"testing"
	"time"

	"lvx-deploy/internal/servicebind"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

func TestShouldWaitForBootstrap_Auto(t *testing.T) {
	o := &Orchestrator{ServiceWaitPolicy: ServiceWaitAuto}

	orig := StdinIsTerminal
	defer func() { StdinIsTerminal = orig }()

	StdinIsTerminal = func() bool { return true }
	if !o.shouldWaitForBootstrap(1) {
		t.Fatal("expected wait for single service with TTY")
	}
	if !o.shouldWaitForBootstrap(2) {
		t.Fatal("expected wait for multiple services with TTY in auto mode")
	}

	StdinIsTerminal = func() bool { return false }
	if o.shouldWaitForBootstrap(1) {
		t.Fatal("expected no wait without TTY in auto mode")
	}
	if o.shouldWaitForBootstrap(3) {
		t.Fatal("expected no wait for multi without TTY in auto mode")
	}
}

func TestShouldWaitForBootstrap_Flags(t *testing.T) {
	o := &Orchestrator{ServiceWaitPolicy: ServiceWaitAlways}
	if !o.shouldWaitForBootstrap(3) {
		t.Fatal("expected wait with ServiceWaitAlways")
	}

	o.ServiceWaitPolicy = ServiceWaitNever
	if o.shouldWaitForBootstrap(1) {
		t.Fatal("expected no wait with ServiceWaitNever")
	}
}

func TestSyncProjectAssetsFromState_RefreshesImageAMI(t *testing.T) {
	imgID := "img-test1234"
	o := &Orchestrator{
		Project: &types.Project{
			Assets: types.ProjectAssets{
				Images: []plan.Image{{
					Component:    plan.ComponentIDName(imgID, "test-image"),
					ModelID:      "mdl-abc12345",
					InstanceType: "g5.xlarge",
					Resolved:     &plan.ImageResolution{Fingerprint: "sha256:abc"},
				}},
				StateImages: []state.Image{{
					Component: state.ComponentID(imgID),
					Status:    state.ImageStatusBuilding,
				}},
			},
		},
		StateProject: testObserved(&types.Project{Assets: types.ProjectAssets{StateImages: []state.Image{{
			Component: state.ComponentID(imgID),
			Status:    state.ImageStatusReady,
			Build: state.ImageBuild{
				Destination: state.ImageDestination{
					AMIID:               "ami-0123456789abcdef0",
					Fingerprint:         "sha256:abc",
					ContainerPort:       8000,
					ContainerHealthPath: "/health",
				},
			},
		}}}}),
	}
	attachTestWorkspace(o, nil)

	o.refreshAssetViews()

	srv := types.Service{Plan: types.ServiceConfig{Name: "api", ImageID: imgID, InstanceType: "g5.xlarge"}}
	out, err := servicebind.BindServiceAssets(srv, o.Project.Assets)
	if err != nil {
		t.Fatalf("BindServiceAssets: %v", err)
	}
	if out.BoundImage.AMIID != "ami-0123456789abcdef0" {
		t.Fatalf("AMI = %q, want ami from live stateImages", out.BoundImage.AMIID)
	}
}

func TestCollectProvisionJobs_SkipsUnready(t *testing.T) {
	o := &Orchestrator{
		Project: &types.Project{
			Services: []types.Service{
				{ID: "srv-a", OnDeploy: common.ActionCreate, Plan: types.ServiceConfig{Name: "a", ImageID: "img-a"}},
				{ID: "srv-b", OnDeploy: common.ActionDelete, Plan: types.ServiceConfig{Name: "b"}},
			},
			Assets: types.ProjectAssets{},
		},
		StateProject: testObserved(&types.Project{}),
		renderer:     render.NewRendererWithWriter(io.Discard),
	}
	attachTestWorkspace(o, nil)
	// No READY image → waiting, not collected.
	jobs := o.collectProvisionJobs()
	if len(jobs) != 0 {
		t.Fatalf("jobs=%d want 0 when assets not ready", len(jobs))
	}
}

func TestServiceNeedsProvision_SkipsDeploying(t *testing.T) {
	o := &Orchestrator{}
	srv := types.Service{
		OnDeploy: common.ActionCreate,
		State: types.ServiceState{
			Status: state.ServiceStatusDeploying,
		},
	}
	if o.serviceNeedsProvision(srv) {
		t.Fatal("DEPLOYING service should not need provision")
	}
}

func TestServiceNeedsProvision_ActiveUpdate(t *testing.T) {
	o := &Orchestrator{}
	srv := types.Service{
		OnDeploy: common.ActionUpdate,
		State: types.ServiceState{
			Status: state.ServiceStatusActive,
		},
	}
	if !o.serviceNeedsProvision(srv) {
		t.Fatal("ACTIVE service with on_deploy UPDATE should need provision (scaling reconcile)")
	}
	if !o.serviceNeedsDeploy(srv) {
		t.Fatal("ACTIVE service with on_deploy UPDATE should need deploy")
	}
}

func TestServiceNeedsBootstrap_DeployingOnly(t *testing.T) {
	o := &Orchestrator{}
	active := types.Service{
		OnDeploy: common.ActionUpdate,
		State:    types.ServiceState{Status: state.ServiceStatusActive},
	}
	if o.serviceNeedsBootstrap(active) {
		t.Fatal("ACTIVE service should not be in bootstrap phase until provision sets DEPLOYING")
	}
	deploying := types.Service{
		State: types.ServiceState{Status: state.ServiceStatusDeploying},
	}
	if !o.serviceNeedsBootstrap(deploying) {
		t.Fatal("DEPLOYING service should need bootstrap")
	}
}

func TestServiceBootstrapReadiness_RequiresPlannedFixedPopulation(t *testing.T) {
	service := types.Service{Plan: types.ServiceConfig{
		Scaling: plan.ServiceScaling{MinInstances: 2, MaxInstances: 2},
	}}

	required, ready := serviceBootstrapReadiness(service, ServiceTargetHealthSnapshot{Healthy: 1, Total: 1})
	if required != 2 || ready {
		t.Fatalf("one-target snapshot = required %d ready %t, want 2 false", required, ready)
	}

	required, ready = serviceBootstrapReadiness(service, ServiceTargetHealthSnapshot{Healthy: 1, Total: 2})
	if required != 2 || ready {
		t.Fatalf("partly healthy snapshot = required %d ready %t, want 2 false", required, ready)
	}

	required, ready = serviceBootstrapReadiness(service, ServiceTargetHealthSnapshot{Healthy: 2, Total: 2})
	if required != 2 || !ready {
		t.Fatalf("fully healthy snapshot = required %d ready %t, want 2 true", required, ready)
	}
}

func TestServiceBootstrapReadiness_FixedScaleInRejectsPredecessorOverlap(t *testing.T) {
	service := types.Service{
		Plan: types.ServiceConfig{Scaling: plan.ServiceScaling{MinInstances: 1, MaxInstances: 1}},
		State: types.ServiceState{ReconciledScaling: &state.ServiceReconciledScaling{
			MinInstances: 2,
			MaxInstances: 2,
		}},
	}

	required, ready := serviceBootstrapReadiness(service, ServiceTargetHealthSnapshot{Healthy: 1, Total: 2})
	if required != 1 || ready {
		t.Fatalf("overlap snapshot = required %d ready %t, want 1 false", required, ready)
	}
}

func TestServiceBootstrapWatch_AppendsTransitions(t *testing.T) {
	var buf strings.Builder
	r := render.NewRendererWithWriter(&buf).WithInteractive(true)
	fixed := time.Date(2026, 8, 10, 18, 49, 22, 0, time.UTC)
	r.WithClock(func() time.Time { return fixed })

	r.StartServiceBootstrapWatch()
	r.UpdateServiceBootstrapWatch([]deployment.ServiceBootstrapStatus{{
		ServiceID:   "srv-1",
		ServiceName: "api",
		Healthy:     0,
		Total:       1,
		Summary:     "instance i-abc: registering with load balancer",
		RawSummary:  "i-abc=initial (Elb.RegistrationInProgress)",
	}})
	fixed = fixed.Add(time.Minute)
	r.UpdateServiceBootstrapWatch([]deployment.ServiceBootstrapStatus{{
		ServiceID:   "srv-1",
		ServiceName: "api",
		Healthy:     0,
		Total:       1,
		Summary:     "instance i-abc: registering with load balancer",
		RawSummary:  "i-abc=initial (Elb.RegistrationInProgress)",
	}})
	fixed = fixed.Add(time.Minute)
	r.UpdateServiceBootstrapWatch([]deployment.ServiceBootstrapStatus{{
		ServiceID:   "srv-1",
		ServiceName: "api",
		Healthy:     0,
		Total:       1,
		Summary:     "instance i-abc: health checks pending",
		RawSummary:  "i-abc=unhealthy (Target.FailedHealthChecks)",
	}})
	r.TickWatchHeartbeat()
	r.EndServiceBootstrapWatch()

	out := buf.String()
	if !strings.Contains(out, "Starting service") {
		t.Fatalf("missing header:\n%s", out)
	}
	deployingLines := 0
	for _, line := range strings.Split(out, "\n") {
		if strings.Contains(line, "api") && strings.Contains(line, "DEPLOYING") {
			deployingLines++
		}
	}
	if deployingLines != 2 {
		t.Fatalf("expected 2 DEPLOYING lines for api, got %d:\n%s", deployingLines, out)
	}
	if !strings.Contains(out, "instance i-abc: registering with load balancer") ||
		!strings.Contains(out, "instance i-abc: health checks pending") {
		t.Fatalf("missing transition details:\n%s", out)
	}
	r.WithLiveFooter(true)
	r.EndServiceBootstrapWatch()
	outAfterEnd := buf.String()
	if !strings.Contains(outAfterEnd, "\x1b[") {
		t.Fatalf("expected ClearLines ANSI when live footer enabled:\n%s", outAfterEnd)
	}
}

func TestMarkBootstrappingServicesFailed_SetsError(t *testing.T) {
	srv := types.Service{
		ID:   "srv-boot01",
		Plan: types.ServiceConfig{Name: "api"},
		State: types.ServiceState{
			Status: state.ServiceStatusDeploying,
			DeployJournal: &state.AWSDeployJournal{
				Version:     1,
				Operation:   state.OperationCreate,
				Status:      state.StatusRunning,
				CurrentStep: types.StepAWSServiceWaitInstance,
				Steps: map[string]state.Step{
					types.StepAWSServiceWaitInstance: {Status: state.StatusRunning},
				},
			},
		},
	}
	o := &Orchestrator{
		Project:      &types.Project{Services: []types.Service{srv}},
		StateProject: testObserved(&types.Project{Services: []types.Service{srv}}),
	}
	attachTestWorkspace(o, nil)

	cause := errors.New("failed to check instance health: boom")
	o.markBootstrappingServicesFailed([]types.Service{srv}, cause)

	got := observedServiceRuntime(o.StateProject.Services[0])
	if got.State.Status != state.ServiceStatusError {
		t.Fatalf("status=%q want ERROR", got.State.Status)
	}
	if got.State.DeployJournal == nil || got.State.DeployJournal.Status != state.StatusFailed {
		t.Fatalf("journal=%+v want failed", got.State.DeployJournal)
	}
	if got.State.DeployJournal.CurrentStep != types.StepAWSServiceWaitReady {
		t.Fatalf("current_step=%q want %q", got.State.DeployJournal.CurrentStep, types.StepAWSServiceWaitReady)
	}
	if !strings.Contains(got.State.DeployJournal.Error, "boom") {
		t.Fatalf("journal error=%q", got.State.DeployJournal.Error)
	}
}

func TestMarkBootstrappingServicesFailed_SkipsNonDeploying(t *testing.T) {
	active := types.Service{
		ID:    "srv-active",
		State: types.ServiceState{Status: state.ServiceStatusActive},
	}
	o := &Orchestrator{
		Project:      &types.Project{Services: []types.Service{active}},
		StateProject: testObserved(&types.Project{Services: []types.Service{active}}),
	}
	attachTestWorkspace(o, nil)

	o.markBootstrappingServicesFailed([]types.Service{active}, errors.New("timeout"))

	if o.StateProject.Services[0].Status != state.ServiceStatusActive {
		t.Fatalf("ACTIVE service should not be marked ERROR")
	}
}

func TestBootstrapFailurePreservesCurrentObservedResources(t *testing.T) {
	service := types.Service{ID: "srv-test", State: types.ServiceState{
		Status: state.ServiceStatusDeploying,
		DeployJournal: &state.AWSDeployJournal{Resources: map[string]state.AWSDeployResource{
			types.ResourceKeyServiceASG:                   {Name: "asg-current"},
			types.ResourceKeyServiceBootstrapListenerRule: {ARN: "arn:rule-created-after-provision"},
		}},
	}}
	o := &Orchestrator{StateProject: testObserved(&types.Project{Services: []types.Service{service}})}
	attachTestWorkspace(o, nil)
	o.markBootstrappingServicesFailed([]types.Service{service}, errors.New("health check failed"))
	got := o.StateProject.Services[0].AWS.DeployJournal.Resources
	if got[types.ResourceKeyServiceASG].Name != "asg-current" || got[types.ResourceKeyServiceBootstrapListenerRule].ARN != "arn:rule-created-after-provision" {
		t.Fatalf("bootstrap failure lost observed resources: %+v", got)
	}
}

func TestFormatBootstrapStatusSummary(t *testing.T) {
	got := formatBootstrapStatusSummary([]deployment.ServiceBootstrapStatus{{
		ServiceName: "api",
		Healthy:     0,
		Total:       1,
		Summary:     "instance i-abc: health checks pending",
	}})
	if !strings.Contains(got, "api") || !strings.Contains(got, "0/1 instances healthy") || !strings.Contains(got, "health checks pending") {
		t.Fatalf("summary=%q", got)
	}
}
