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
	"time"

	"lvx-deploy/internal/deploy/inflight"
	"lvx-deploy/internal/planner"
	"lvx-deploy/internal/repository"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

func TestDeploymentTimerPersistsAcrossWatchesAndScopesRetries(t *testing.T) {
	t.Chdir(t.TempDir())
	repo := repository.New()
	desired := plan.Project{ID: "prj-test0001", Name: "timer"}
	imageOp := planner.Operation{ComponentType: common.ComponentKindImage, ComponentID: "img-original", Action: common.ActionStaging}
	serviceOp := planner.Operation{ComponentType: common.ComponentKindService, ComponentID: "srv-original", Action: common.ActionCreate}
	initial := &planner.ExecutionPlan{Operations: []planner.Operation{imageOp, serviceOp}}
	start := time.Date(2026, 9, 1, 10, 0, 0, 0, time.UTC)
	later := start.Add(12 * time.Minute)

	first, err := NewOrchestrator(&desired, &state.Project{}, WithRepository(repo))
	if err != nil {
		t.Fatal(err)
	}
	first.ExecutionPlan = initial
	if got, label, err := first.startDeploymentTimer(start); err != nil || !got.Equal(start) || label != "" {
		t.Fatalf("initial timer = %v, %q, %v", got, label, err)
	}

	tests := []struct {
		name   string
		resume bool
		ops    []planner.Operation
		want   time.Time
	}{
		{name: "resume after detach", resume: true, ops: []planner.Operation{imageOp}, want: start},
		{name: "apply remaining work after failure", ops: []planner.Operation{serviceOp}, want: start},
		{name: "unrelated work", ops: []planner.Operation{{ComponentType: common.ComponentKindImage, ComponentID: "img-other", Action: common.ActionStaging}}, want: later},
	}
	observed, err := repo.ReadState()
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			o, err := NewOrchestrator(&desired, &observed, WithRepository(repo))
			if err != nil {
				t.Fatal(err)
			}
			o.ResumeMode = test.resume
			o.ExecutionPlan = &planner.ExecutionPlan{Operations: test.ops}
			if got, label, err := o.startDeploymentTimer(later); err != nil || !got.Equal(test.want) || label != "" {
				t.Fatalf("timer = %v, %q, %v; want %v", got, label, err, test.want)
			}
			disk, err := repo.ReadState()
			if err != nil {
				t.Fatal(err)
			}
			if disk.ActiveDeployment == nil || !disk.ActiveDeployment.StartedAt.Equal(test.want) {
				t.Fatalf("persisted timer = %+v; want %v", disk.ActiveDeployment, test.want)
			}
		})
	}
}

func TestDeploymentTimerLegacyStartRemainsUnknownAfterRetry(t *testing.T) {
	t.Chdir(t.TempDir())
	repo := repository.New()
	desired := plan.Project{ID: "prj-test0001", Name: "timer"}
	start := time.Date(2026, 9, 1, 10, 0, 0, 0, time.UTC)
	work := inflight.Report{ServicesBootstrapping: []inflight.Item{{ID: "srv-original"}}}
	execution := &planner.ExecutionPlan{Operations: []planner.Operation{
		{ComponentType: common.ComponentKindService, ComponentID: "srv-original", Action: common.ActionCreate},
	}}

	o, err := NewOrchestrator(&desired, &state.Project{}, WithRepository(repo))
	if err != nil {
		t.Fatal(err)
	}
	o.ExecutionPlan = execution
	o.ResumeMode = true
	o.RememberLegacyDeployment(execution, work)
	if got, label, err := o.startDeploymentTimer(start); err != nil || !got.Equal(start) || label != "since resuming watch" {
		t.Fatalf("resume timer = %v, %q, %v", got, label, err)
	}

	observed, err := repo.ReadState()
	if err != nil {
		t.Fatal(err)
	}
	if observed.ActiveDeployment == nil || !observed.ActiveDeployment.StartedAt.IsZero() {
		t.Fatalf("missing original start was replaced: %+v", observed.ActiveDeployment)
	}
	retried, err := NewOrchestrator(&desired, &observed, WithRepository(repo))
	if err != nil {
		t.Fatal(err)
	}
	retried.ExecutionPlan = execution
	later := start.Add(time.Minute)
	if got, label, err := retried.startDeploymentTimer(later); err != nil || !got.Equal(later) || label != "since retrying deployment" {
		t.Fatalf("retry timer = %v, %q, %v", got, label, err)
	}
}

func TestDeploymentTimerSaveFailurePreventsCloudWork(t *testing.T) {
	t.Chdir(t.TempDir())
	disk := repository.New()
	writeKeyAuthReconcileFixture(t, disk, common.ActionCreate)
	provider := &keyAuthReconcileProvider{}
	o := readKeyAuthReconcileOrchestrator(t, disk, provider)
	cause := errors.New("timer checkpoint failed")
	WithRepository(&failingObservedStateRepository{Repository: disk, err: cause})(o)

	if err := o.DeployPlan(context.Background()); !errors.Is(err, cause) {
		t.Fatalf("deploy error = %v, want %v", err, cause)
	}
	if provider.createCalls != 0 || o.StateProject.ActiveDeployment != nil {
		t.Fatalf("deployment started without a timer checkpoint: calls = %d, active = %+v", provider.createCalls, o.StateProject.ActiveDeployment)
	}
}
