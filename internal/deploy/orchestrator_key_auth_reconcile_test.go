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
	"io"
	"lvx-deploy/internal/deploy/deployment"
	"lvx-deploy/internal/deploy/render"
	"strings"
	"testing"
	"time"

	"lvx-deploy/internal/authmanifest"
	"lvx-deploy/internal/planner"
	"lvx-deploy/internal/repository"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

type keyAuthReconcileProvider struct {
	stubCloudProvider
	failSync         bool
	failKeyOperation common.Action
	failedKeyOnce    bool
	createCalls      int
	rotateCalls      int
	deleteCalls      int
	syncCalls        int
	lastSync         map[string]common.ServiceAuthManifest
}

func (p *keyAuthReconcileProvider) DeployKey(_ context.Context, _ types.Key, observer KeyDeployStepObserver) (*KeyDeployment, error) {
	p.createCalls++
	if p.shouldFailKey(common.ActionCreate) {
		return nil, emitKeyLifecycleFailure(observer, types.StepAWSKeySecretEnsure)
	}
	if err := emitKeyLifecycle(observer, types.AWSKeyDeployStepOrder); err != nil {
		return nil, err
	}
	return &KeyDeployment{SecretARN: "arn:secret:key-1", Token: "lvx_create"}, nil
}

func (p *keyAuthReconcileProvider) RotateKey(_ context.Context, _ types.Key, observer KeyDeployStepObserver) (*KeyDeployment, error) {
	p.rotateCalls++
	if p.shouldFailKey(common.ActionRotate) {
		return nil, emitKeyLifecycleFailure(observer, types.StepAWSKeySecretRotate)
	}
	steps := []string{
		types.StepAWSKeyDeployStart,
		types.StepAWSKeyVerifyEndpoint,
		types.StepAWSKeySecretRotate,
		types.StepAWSKeyDeployComplete,
	}
	if err := emitKeyLifecycle(observer, steps); err != nil {
		return nil, err
	}
	return &KeyDeployment{SecretARN: "arn:secret:key-1", Token: "lvx_rotate"}, nil
}

func (p *keyAuthReconcileProvider) DeleteKey(_ context.Context, _ types.Key, observer KeyDeployStepObserver) error {
	p.deleteCalls++
	if p.shouldFailKey(common.ActionDelete) {
		return emitKeyLifecycleFailure(observer, types.StepAWSKeySecretDelete)
	}
	return emitKeyLifecycle(observer, types.AWSKeyDeleteStepOrder)
}

func (p *keyAuthReconcileProvider) shouldFailKey(action common.Action) bool {
	if p.failKeyOperation != action || p.failedKeyOnce {
		return false
	}
	p.failedKeyOnce = true
	return true
}

func (p *keyAuthReconcileProvider) SyncServiceAuthManifests(_ context.Context, _ string, manifests map[string]common.ServiceAuthManifest) error {
	p.syncCalls++
	p.lastSync = manifests
	if p.failSync {
		return errors.New("injected auth manifest write failure")
	}
	return nil
}

func emitKeyLifecycle(observer KeyDeployStepObserver, steps []string) error {
	for _, step := range steps {
		if err := observer(deployment.StepEvent{StepKey: step, Status: state.StatusRunning}); err != nil {
			return err
		}
		if err := observer(deployment.StepEvent{StepKey: step, Status: state.StatusSuccess}); err != nil {
			return err
		}
	}
	return nil
}

func emitKeyLifecycleFailure(observer KeyDeployStepObserver, failedStep string) error {
	var completed []string
	switch failedStep {
	case types.StepAWSKeySecretEnsure, types.StepAWSKeySecretRotate:
		completed = []string{types.StepAWSKeyDeployStart, types.StepAWSKeyVerifyEndpoint}
	case types.StepAWSKeySecretDelete:
		completed = []string{types.StepAWSKeyDeleteStart}
	}
	if err := emitKeyLifecycle(observer, completed); err != nil {
		return err
	}
	if err := observer(deployment.StepEvent{StepKey: failedStep, Status: state.StatusRunning}); err != nil {
		return err
	}
	cause := errors.New("injected key provider failure")
	if err := observer(deployment.StepEvent{StepKey: failedStep, Status: state.StatusFailed, Error: cause.Error()}); err != nil {
		return err
	}
	return &StepError{StepKey: failedStep, Err: cause}
}

func TestKeyMutation_AuthManifestFailureReloadsAndReconciles(t *testing.T) {
	tests := []struct {
		name                 string
		action               common.Action
		wantCreateCalls      int
		wantRotateCalls      int
		wantDeleteCalls      int
		wantSecretRevision   int64
		wantManifestKeyCount int
	}{
		{name: "create", action: common.ActionCreate, wantCreateCalls: 1, wantSecretRevision: 1, wantManifestKeyCount: 1},
		{name: "rotate", action: common.ActionRotate, wantRotateCalls: 1, wantSecretRevision: 2, wantManifestKeyCount: 1},
		{name: "delete", action: common.ActionDelete, wantDeleteCalls: 1, wantManifestKeyCount: 0},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Chdir(t.TempDir())
			repo := repository.New()
			writeKeyAuthReconcileFixture(t, repo, test.action)

			provider := &keyAuthReconcileProvider{failSync: true}
			first := readKeyAuthReconcileOrchestrator(t, repo, provider)
			if err := first.DeployPlan(context.Background()); err == nil || !containsError(err, "injected auth manifest write failure") {
				t.Fatalf("first deploy error = %v", err)
			}
			assertKeyMutationPersisted(t, repo, test.action, test.wantSecretRevision)

			provider.failSync = false
			retry := readKeyAuthReconcileOrchestrator(t, repo, provider)
			if !retry.ExecutionPlan.NeedsAuthManifestSync() || len(retry.ExecutionPlan.Operations) != 1 || retry.ExecutionPlan.Operations[0].ComponentType != common.ComponentKindAuthManifest {
				t.Fatalf("retry plan = %+v", retry.ExecutionPlan)
			}
			active := retry.StateProject.ActiveDeployment
			if active == nil || active.StartedAt.IsZero() {
				t.Fatalf("failed deployment lost its start time: %+v", active)
			}
			var output bytes.Buffer
			retry.SetRenderer(render.NewRendererWithWriter(&output).WithLiveFooter(false).WithClock(func() time.Time {
				return active.StartedAt.Add(12 * time.Minute)
			}))
			if err := retry.DeployPlan(context.Background()); err != nil {
				t.Fatalf("reconciliation retry: %v", err)
			}
			if !strings.Contains(output.String(), "Deployment complete! (12m 00s)") {
				t.Fatalf("retry did not report total elapsed time:\n%s", output.String())
			}

			if provider.createCalls != test.wantCreateCalls || provider.rotateCalls != test.wantRotateCalls || provider.deleteCalls != test.wantDeleteCalls {
				t.Fatalf("key calls create=%d rotate=%d delete=%d", provider.createCalls, provider.rotateCalls, provider.deleteCalls)
			}
			manifest := provider.lastSync["srv-1"]
			if len(manifest.Endpoints) != 1 || len(manifest.Endpoints[0].Keys) != test.wantManifestKeyCount {
				t.Fatalf("reconciled manifest = %+v", manifest)
			}

			settled := readKeyAuthReconcileOrchestrator(t, repo, provider)
			if settled.StateProject.ActiveDeployment != nil {
				t.Fatal("successful retry should retire the deployment timer")
			}
			if settled.ExecutionPlan.NeedsAuthManifestSync() || len(settled.ExecutionPlan.Operations) != 0 {
				t.Fatalf("settled execution plan = %+v", settled.ExecutionPlan)
			}
		})
	}
}

func TestKeyMutation_ProviderFailurePersistsReloadsAndRetries(t *testing.T) {
	tests := []struct {
		name       string
		action     common.Action
		failedStep string
	}{
		{name: "create", action: common.ActionCreate, failedStep: types.StepAWSKeySecretEnsure},
		{name: "rotate", action: common.ActionRotate, failedStep: types.StepAWSKeySecretRotate},
		{name: "delete", action: common.ActionDelete, failedStep: types.StepAWSKeySecretDelete},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Chdir(t.TempDir())
			repo := repository.New()
			writeKeyAuthReconcileFixture(t, repo, test.action)
			provider := &keyAuthReconcileProvider{failKeyOperation: test.action}

			first := readKeyAuthReconcileOrchestrator(t, repo, provider)
			if err := first.DeployPlan(context.Background()); err == nil || !containsError(err, "injected key provider failure") {
				t.Fatalf("first deploy error = %v", err)
			}
			persistedPlan, err := repo.ReadPlan()
			if err != nil {
				t.Fatal(err)
			}
			persistedState, err := repo.ReadState()
			if err != nil {
				t.Fatal(err)
			}
			if len(persistedPlan.Keys) != 1 || persistedPlan.Keys[0].OnDeploy != test.action {
				t.Fatalf("plan intent = %+v", persistedPlan.Keys)
			}
			if len(persistedState.Keys) != 1 || persistedState.Keys[0].Status != state.KeyStatusError || persistedState.Keys[0].AWS == nil {
				t.Fatalf("failed key state = %+v", persistedState.Keys)
			}
			journal := persistedState.Keys[0].AWS.DeployJournal
			if journal == nil || journal.Status != state.StatusFailed || journal.CurrentStep != test.failedStep || journal.Steps[test.failedStep].Status != state.StatusFailed {
				t.Fatalf("failed journal = %+v", journal)
			}
			startStep := types.StepAWSKeyDeployStart
			if test.action == common.ActionDelete {
				startStep = types.StepAWSKeyDeleteStart
			}
			if journal.Steps[startStep].Status != state.StatusSuccess {
				t.Fatalf("completed provider event was not persisted: %+v", journal.Steps[startStep])
			}

			retry := readKeyAuthReconcileOrchestrator(t, repo, provider)
			if err := retry.DeployPlan(context.Background()); err != nil {
				t.Fatalf("retry deploy: %v", err)
			}
			settled := readKeyAuthReconcileOrchestrator(t, repo, provider)
			if len(settled.ExecutionPlan.Operations) != 0 {
				t.Fatalf("settled execution plan = %+v", settled.ExecutionPlan)
			}
		})
	}
}

func writeKeyAuthReconcileFixture(t *testing.T, repo *repository.ProjectRepository, action common.Action) {
	t.Helper()
	networkPlan := plan.DefaultNetwork("", 0)
	networkPlan.Foundation.OnDeploy = ""
	projectPlan := plan.Project{
		ID:       "prj-test0001",
		Provider: plan.Provider{AWS: &plan.ProviderAWS{Region: "us-west-2"}},
		Network:  networkPlan,
		Images: []plan.Image{{
			Component: plan.ComponentIDName("img-1", "image"),
			Resolved:  &plan.ImageResolution{Fingerprint: "image-fingerprint"},
		}},
		Services: []plan.Service{{
			Component:          plan.ComponentIDName("srv-1", "api"),
			ImageID:            "img-1",
			InstanceType:       "g5.xlarge",
			TensorParallelSize: 1,
			Scaling:            plan.ServiceScaling{MinInstances: 1, MaxInstances: 1},
		}},
		Endpoints: []plan.Endpoint{{
			Component:  plan.ComponentIDName("ept-1", "endpoint"),
			ServiceID:  "srv-1",
			PathPrefix: "/",
		}},
		Keys: []plan.Key{{
			Component:       plan.Component{ID: "key-1", Name: "client", OnDeploy: action},
			EndpointID:      "ept-1",
			RateLimitPerMin: 60,
		}},
	}
	projectState := state.Project{
		ID:       "prj-test0001",
		Provider: state.ProjectProvider{AWS: &state.ProviderAWS{Region: "us-west-2", Storage: state.Storage{BucketName: "bucket"}}},
		Images: []state.Image{{
			Component: state.ComponentIDName("img-1", "image"),
			Status:    state.ImageStatusReady,
			Build:     state.ImageBuild{Destination: state.ImageDestination{Fingerprint: "image-fingerprint"}},
		}},
		Services: []state.Service{{
			Component: state.ComponentIDName("srv-1", "api"),
			Status:    state.ServiceStatusActive,
			AWS: &state.ServiceAWS{
				ReconciledScaling: &state.ServiceReconciledScaling{MinInstances: 1, MaxInstances: 1},
				ReconciledLogging: &state.ServiceReconciledLogging{UsageEnabled: true, UsageRetentionDays: 7},
			},
		}},
		Endpoints: []state.Endpoint{{
			Component: state.ComponentIDName("ept-1", "endpoint"),
			Status:    state.EndpointStatusActive,
			AWS:       &state.EndpointAWS{URL: "http://api.example.test"},
		}},
	}
	if action != common.ActionCreate {
		projectState.Keys = []state.Key{{
			Component: state.ComponentIDName("key-1", "client"),
			Status:    state.KeyStatusActive,
			AWS:       &state.KeyAWS{SecretARN: "arn:secret:key-1", SecretRevision: 1},
		}}
	}

	baselinePlan := projectPlan
	baselinePlan.Keys = append([]plan.Key(nil), projectPlan.Keys...)
	baselinePlan.Keys[0].OnDeploy = ""
	merged, err := repository.MergeProjects(baselinePlan, projectState)
	if err != nil {
		t.Fatal(err)
	}
	manifest := authmanifest.Build(merged, time.Unix(1, 0))["srv-1"]
	projectState.Services[0].AWS.ReconciledAuthManifest = &state.ServiceReconciledAuthManifest{
		Fingerprint: authmanifest.Fingerprint(manifest),
		Revision:    manifest.Revision,
	}

	if err := repo.WritePlan(projectPlan); err != nil {
		t.Fatal(err)
	}
	if err := repo.WriteState(projectState); err != nil {
		t.Fatal(err)
	}
}

func readKeyAuthReconcileOrchestrator(t *testing.T, repo *repository.ProjectRepository, provider CloudProvider) *Orchestrator {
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
	o.ExecutionPlan, err = o.BuildExecutionPlan(planner.ExecutionPlanOptions{Mode: planner.PlanModeLocal})
	if err != nil {
		t.Fatal(err)
	}
	return o
}

func assertKeyMutationPersisted(t *testing.T, repo *repository.ProjectRepository, action common.Action, wantRevision int64) {
	t.Helper()
	projectPlan, err := repo.ReadPlan()
	if err != nil {
		t.Fatal(err)
	}
	projectState, err := repo.ReadState()
	if err != nil {
		t.Fatal(err)
	}
	if action == common.ActionDelete {
		if len(projectPlan.Keys) != 0 || len(projectState.Keys) != 0 {
			t.Fatalf("deleted key remained: plan=%+v state=%+v", projectPlan.Keys, projectState.Keys)
		}
		return
	}
	if len(projectPlan.Keys) != 1 || projectPlan.Keys[0].OnDeploy != "" {
		t.Fatalf("key plan intent did not settle: %+v", projectPlan.Keys)
	}
	if len(projectState.Keys) != 1 || projectState.Keys[0].AWS == nil || projectState.Keys[0].AWS.SecretRevision != wantRevision {
		t.Fatalf("key state = %+v, want revision %d", projectState.Keys, wantRevision)
	}
}
